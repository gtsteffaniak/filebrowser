package cmd

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

var (
	configPath string
)

func setRule(backendSourcePath, indexPath, ruleCategory, value string, allow bool) error {
	if backendSourcePath == "" {
		return fmt.Errorf("backend source path is missing; check --source / -s")
	}
	if indexPath == "" {
		return fmt.Errorf("--path / -p is required (index path within the source, e.g. /)")
	}
	if ruleCategory == "" {
		return fmt.Errorf("role is required: use --role / -r <user|group|all>")
	}
	if ruleCategory != "all" && value == "" {
		return fmt.Errorf("value is required when role is 'user' or 'group': use --value / -v <username|groupname>")
	}

	parsedPath, err := utils.ParseSanitizedIndexPath(indexPath, true)
	if err != nil {
		return err
	}

	if allow {
		switch ruleCategory {
		case "user":
			err = state.AllowUser(backendSourcePath, parsedPath, value)
		case "group":
			err = state.AllowGroup(backendSourcePath, parsedPath, value)
		default:
			return fmt.Errorf("invalid role for allow: must be 'user' or 'group'")
		}
	} else {
		switch ruleCategory {
		case "user":
			err = state.DenyUser(backendSourcePath, parsedPath, value)
		case "group":
			err = state.DenyGroup(backendSourcePath, parsedPath, value)
		case "all":
			err = state.DenyAll(backendSourcePath, parsedPath)
		default:
			return fmt.Errorf("invalid role: must be 'user', 'group', or 'all'")
		}
	}

	if err != nil {
		return fmt.Errorf("failed to add or update rule: %w", err)
	}

	action := "deny"
	if allow {
		action = "allow"
	}
	if ruleCategory == "all" {
		fmt.Printf("successfully added %s rule for all users on index path '%s' in filesystem path '%s'\n", action, indexPath, backendSourcePath)
	} else {
		fmt.Printf("successfully added %s rule for %s '%s' on index path '%s' in filesystem path '%s'\n", action, ruleCategory, value, indexPath, backendSourcePath)
	}
	return nil
}

func parseCSV(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func bindingActions(b *SetBindingCmd, ctx *kong.Context) access.FileActions {
	anyAction := kongFlagSet(ctx, "read") || kongFlagSet(ctx, "download") ||
		kongFlagSet(ctx, "create") || kongFlagSet(ctx, "modify") || kongFlagSet(ctx, "delete")
	fullSet := kongFlagSet(ctx, "full")
	if b.Full {
		return access.FileActions{
			Read:     true,
			Download: true,
			Create:   true,
			Modify:   true,
			Delete:   true,
		}
	}
	if anyAction || fullSet {
		return access.FileActions{
			Read:     b.Read,
			Download: b.Download,
			Create:   b.Create,
			Modify:   b.Modify,
			Delete:   b.Delete,
		}
	}
	return access.FileActions{
		Read:     true,
		Download: true,
		Create:   true,
		Modify:   true,
		Delete:   true,
	}
}

func configuredSourceNames() []string {
	var names []string
	for _, src := range settings.Config.Server.Sources {
		if src == nil || src.Path == "" {
			continue
		}
		name := src.Name
		if name == "" {
			name = src.Path
		}
		names = append(names, name)
	}
	return names
}

func setBinding(sourceName string, allSources bool, group, membersCSV string, membersSet bool, actions access.FileActions) error {
	group = strings.TrimSpace(group)
	if group == "" {
		return fmt.Errorf("group is required: use --group / -g")
	}
	var names []string
	if allSources {
		names = configuredSourceNames()
		if len(names) == 0 {
			return fmt.Errorf("no sources configured")
		}
	} else {
		names = []string{strings.TrimSpace(sourceName)}
	}
	members := parseCSV(membersCSV)
	for _, name := range names {
		if settings.AccessGroupBindingLocked(name, group) {
			if !membersSet {
				return fmt.Errorf("failed to bind group %q to source %q: %s", group, name, settings.AccessGroupBindingLockMessage)
			}
			if err := state.SetGroupMembers(group, members); err != nil {
				return fmt.Errorf("failed to set members for group %q: %w", group, err)
			}
			fmt.Printf("successfully set members for group %q on locked source %q\n", group, name)
			continue
		}
		if err := state.UpsertSourceBinding(name, group, actions, members, membersSet); err != nil {
			return fmt.Errorf("failed to bind group %q to source %q: %w", group, name, err)
		}
		fmt.Printf("successfully bound group %q to source %q\n", group, name)
	}
	return nil
}

func setGroupMembers(group, membersCSV string) error {
	group = strings.TrimSpace(group)
	if group == "" {
		return fmt.Errorf("group name is required: use --name / -n")
	}
	if strings.EqualFold(group, access.AdministratorsGroup) {
		return fmt.Errorf("cannot set members on the system %s group", access.AdministratorsGroup)
	}
	if err := state.SetGroupMembers(group, parseCSV(membersCSV)); err != nil {
		return fmt.Errorf("failed to set members for group %q: %w", group, err)
	}
	fmt.Printf("successfully set members for group %q\n", group)
	return nil
}

func setUser(username, password string, asAdmin bool) error {
	user, err := state.GetUserByUsername(username)
	if err != nil {
		newUser := users.User{
			FrontendUser: users.FrontendUser{
				Username:    username,
				LoginMethod: users.LoginMethodPassword,
			},
		}
		for _, source := range settings.Config.Server.SourceMap {
			if source.Config.DefaultEnabled {
				newUser.BackendScopes = append(newUser.BackendScopes, users.BackendScope{
					Path:  source.Path,
					Scope: source.Config.DefaultUserScope,
				})
			}
		}

		if asAdmin {
			logger.Infof("Creating user as admin: %s\n", username)
		} else {
			logger.Infof("Creating non-admin user: %s\n", username)
		}
		newUser.Permissions = settings.ConvertPermissionsToUsers(settings.Config.UserDefaults.Account.Permissions)
		newUser.Permissions.Admin = asAdmin
		err = state.CreateUser(&newUser, password)
		if err != nil {
			return fmt.Errorf("could not create user: %v", err)
		}
		if dirErr := files.MakeUserDirs(&newUser, true); dirErr != nil {
			logger.Error(dirErr.Error())
		}
		fmt.Printf("successfully created user")
		return nil
	}
	if user.LoginMethod != users.LoginMethodPassword {
		logger.Infof("Converting user %s from %s to password login method", username, user.LoginMethod)
	}
	user.TOTPSecret = ""
	user.TOTPNonce = ""
	user.LoginMethod = users.LoginMethodPassword
	if asAdmin {
		user.Permissions.Admin = true
	}
	if user.Version == 0 {
		user.Version = users.CurrentUserMigrationVersion
	}
	err = state.UpdateUser(&user, password, "password", "totpSecret", "totpNonce", "loginMethod", "permissions", "version")
	if err != nil {
		return fmt.Errorf("could not update user: %v", err)
	}
	fmt.Printf("successfully updated user: %s\n", username)
	return nil
}

func promoteUser(username string) error {
	user, err := state.GetUserByUsername(username)
	if err != nil {
		return fmt.Errorf("user %s not found", username)
	}
	if user.LoginMethod != users.LoginMethodPassword {
		return fmt.Errorf("user %s cannot be promoted: only password-login users can be granted admin via CLI", username)
	}
	if user.Permissions.Admin {
		fmt.Printf("user %s is already an admin\n", username)
		return nil
	}
	user.Permissions.Admin = true
	if user.Version == 0 {
		user.Version = users.CurrentUserMigrationVersion
	}
	err = state.UpdateUser(&user, "", "permissions")
	if err != nil {
		return fmt.Errorf("could not promote user: %v", err)
	}
	fmt.Printf("successfully promoted user to admin: %s\n", username)
	return nil
}

func askQuestion(reader *bufio.Reader, prompt string, defaultValue string) string {
	fmt.Printf("%s (default: %s): ", prompt, defaultValue)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(input)
	if input == "" {
		return defaultValue
	}
	return input
}

func askYesNoQuestion(reader *bufio.Reader, prompt string, defaultValue string) bool {
	for {
		answer := askQuestion(reader, prompt, defaultValue)
		answer = strings.ToLower(answer)
		if answer == "yes" || answer == "y" {
			return true
		}
		if answer == "no" || answer == "n" {
			return false
		}
		fmt.Println("Error: Invalid input. Please enter 'yes' or 'no'.")
	}
}

func createConfig(configpath string, noInput bool) error {
	if noInput {
		return fmt.Errorf("'setup' requires interactive input; rerun without --no-input")
	}

	reader := bufio.NewReader(os.Stdin)
	config := settings.SetDefaults(false)
	config.Server.Sources = []*settings.Source{{Path: "./"}}

	if configpath == "" {
		configpath = "config.yaml"
	}

	fmt.Println("--- Starting Configuration Setup ---")
	realPath := ""
	for {
		config.Server.Sources[0].Path = askQuestion(reader, "What is the source filesystem path?", "./")
		absolutePath, err := filepath.Abs(config.Server.Sources[0].Path)
		if err == nil {
			var isDir bool
			realPath, isDir, _ = iteminfo.ResolveSymlinks(absolutePath)
			if realPath != "" && isDir {
				break
			}
		}
		fmt.Printf("Error: The path '%s' does not exist or isn't valid. Please try again.\n", config.Server.Sources[0].Path)
	}
	defaultSourceName := filepath.Base(realPath)
	sourceName := askQuestion(reader, "What should the first source name be?", defaultSourceName)
	if sourceName != defaultSourceName {
		config.Server.Sources[0].Name = sourceName
	}

	for {
		portStr := askQuestion(reader, "What port should the server listen on?", "80")
		port, err := strconv.Atoi(portStr)
		if err == nil && (port >= 1 && port <= 65535) {
			config.Http.Port = port
			break
		}
		fmt.Printf("Error: '%s' is not a valid port. Please enter a number between 1 and 65535.\n", portStr)
	}

	config.Server.Logging = []settings.LogConfig{
		{
			Output: "stdout",
			Levels: "info|warning|error",
		},
	}

	for {
		// "database.db" is the reserved legacy-bolt filename and is rejected
		// at startup (see backend/cmd/migrate.go), so the wizard must not
		// suggest it as the default.
		config.Server.DatabaseV2.Path = askQuestion(reader, "What should the file name and path be for the database?", "./filebrowser.sqlite")
		if strings.HasSuffix(config.Server.DatabaseV2.Path, ".sqlite") {
			break
		}
		fmt.Printf("Error: '%s' is not a valid path. Please enter a path to a file ending in .sqlite", config.Server.DatabaseV2.Path)
	}
	const defaultFrontendName = "FileBrowser Quantum"
	brandName := askQuestion(reader, "What should the application brand name be?", defaultFrontendName)
	if brandName != defaultFrontendName {
		config.Frontend.Name = brandName
	}
	adminUsername := askQuestion(reader, "What should the default admin username be?", "admin")
	if adminUsername != "admin" {
		config.Auth.Methods.PasswordAuth.AdminUsername = adminUsername
	}
	const adminPasswordGenerateDefault = "generate on startup"
	adminPassword := askQuestion(reader, "What should the default admin password be?", adminPasswordGenerateDefault)
	if adminPassword != "" && !strings.EqualFold(adminPassword, adminPasswordGenerateDefault) {
		config.Auth.Methods.PasswordAuth.AdminPassword = adminPassword
	}

	modifyDefault := askYesNoQuestion(reader, "Should a new user be able to modify content by default?", "no")
	config.Server.Sources[0].Config.DefaultPermissions = &users.SourceFilePermissions{
		View:     true,
		Download: true,
		Modify:   modifyDefault,
		Create:   modifyDefault,
		Delete:   modifyDefault,
	}
	config.UserDefaults.Account.Permissions.Share = askYesNoQuestion(reader, "Should a new user be able to create shares by default?", "no")

	fmt.Println("--- 	Configuration Complete 	---")

	yamlData, err := generateSetupConfigYAML(&config)
	if err != nil {
		return fmt.Errorf("generating config YAML: %w", err)
	}

	err = os.WriteFile(configpath, []byte(yamlData), 0600)
	if err != nil {
		return fmt.Errorf("writing config file: %w", err)
	}
	if _, err := os.Stat(config.Server.DatabaseV2.Path); err == nil {
		response := askYesNoQuestion(reader, "Database specified already exists. Move database file to backup to start fresh?", "no")
		if !response {
			return nil
		}
		backupPath := config.Server.DatabaseV2.Path + ".bak"
		err = os.Rename(config.Server.DatabaseV2.Path, backupPath)
		if err != nil {
			fmt.Printf("Error moving database file to backup: %v\n", err)
		} else {
			fmt.Printf("Database file moved to backup: %s\n", backupPath)
		}
	}
	return nil
}

// setupConfigYAMLCandidates lists on-disk setup templates for config.generated.yaml.
var setupConfigYAMLCandidates = []string{
	"frontend/public/config.generated.yaml",
	"../frontend/public/config.generated.yaml",
	"internal/web/dist/config.generated.yaml",
	"../internal/web/dist/config.generated.yaml",
	"backend/internal/web/dist/config.generated.yaml",
}

func readSetupConfigTemplateYAML() (string, error) {
	return settings.ReadFirstExistingFile(setupConfigYAMLCandidates)
}

func generateSetupConfigYAML(config *settings.Settings) (string, error) {
	embeddedYaml, err := readSetupConfigTemplateYAML()
	if err == nil {
		return settings.GenerateConfigYamlWithEmbedded(config, true, false, false, embeddedYaml)
	}
	return settings.GenerateConfigYaml(config, true, false, false)
}

func generateYaml() {
	generateConfig := os.Getenv("FILEBROWSER_GENERATE_CONFIG") == "true"
	if generateConfig || settings.Env.IsDevMode {
		logger.Info("Generating config.yaml")
		settings.GenerateYaml()
	}

	if generateConfig {
		os.Exit(0)
	}
}

func SplitByMultiple(str string) []string {
	delimiters := []rune{'|', ',', ' '}
	return strings.FieldsFunc(str, func(r rune) bool {
		for _, d := range delimiters {
			if r == d {
				return true
			}
		}
		return false
	})
}
