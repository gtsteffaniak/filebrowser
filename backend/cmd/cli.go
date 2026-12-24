package cmd

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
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

// setUserScope grants a user access to a source or changes an existing grant. An empty
// scope or nil permissions keep the existing grant's value; for a new grant they fall back
// to the source's defaultUserScope and default permissions, as the users API does.
func setUserScope(username, sourceKey, scope string, perms *users.SourceFilePermissions) error {
	user, migrated, source, err := loadUserAndSource(username, sourceKey)
	if err != nil {
		return err
	}
	if scope != "" {
		parsed, parseErr := utils.ParseSanitizedIndexPath(scope, true)
		if parseErr != nil {
			return fmt.Errorf("invalid --scope: %w", parseErr)
		}
		scope = parsed.String()
	}
	scopes := user.GetFrontendScopes()
	i := slices.IndexFunc(scopes, func(s users.FrontendScope) bool { return s.Name == source.Name })
	if i < 0 {
		scopes = append(scopes, users.FrontendScope{Name: source.Name})
		i = len(scopes) - 1
	}
	if scope != "" {
		scopes[i].Scope = scope
	}
	if perms != nil {
		scopes[i].Permissions = perms
	}
	user.FrontendScopes = scopes
	if err = state.UpdateUser(&user, "", append([]string{"scopes"}, migrated...)...); err != nil {
		return fmt.Errorf("could not update scopes for user %s: %w", username, err)
	}
	updated, err := state.GetUserByUsername(username)
	if err != nil {
		return err
	}
	for _, s := range updated.GetFrontendScopes() {
		if s.Name == source.Name {
			fmt.Printf("user %s can access source '%s' at %s with permissions: %s\n", username, s.Name, s.Scope, formatSourcePermissions(*s.Permissions))
		}
	}
	return nil
}

// removeUserScope revokes a user's access to a source. A removed defaultEnabled source
// stays removed across restarts.
func removeUserScope(username, sourceKey string) error {
	user, migrated, source, err := loadUserAndSource(username, sourceKey)
	if err != nil {
		return err
	}
	scopes := user.GetFrontendScopes()
	remaining := slices.DeleteFunc(slices.Clone(scopes), func(s users.FrontendScope) bool { return s.Name == source.Name })
	if len(remaining) == len(scopes) {
		return fmt.Errorf("user %s has no access to source '%s'", username, source.Name)
	}
	if len(remaining) == 0 {
		return fmt.Errorf("cannot remove source '%s': it is the only source user %s can access", source.Name, username)
	}
	user.FrontendScopes = remaining
	if err = state.UpdateUser(&user, "", append([]string{"scopes"}, migrated...)...); err != nil {
		return fmt.Errorf("could not update scopes for user %s: %w", username, err)
	}
	fmt.Printf("removed access to source '%s' for user %s\n", source.Name, username)
	return nil
}

func listUserScopes(out io.Writer, username string) error {
	user, _, err := loadUserForScopeEdit(username)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SOURCE\tSCOPE\tPERMISSIONS")
	for _, s := range user.GetFrontendScopes() {
		fmt.Fprintf(w, "%s\t%s\t%s\n", s.Name, s.Scope, formatSourcePermissions(*s.Permissions))
	}
	return w.Flush()
}

// loadUserForScopeEdit returns the user with the startup scope normalization applied, and
// the fields it changed that a scope edit must save alongside "scopes".
func loadUserForScopeEdit(username string) (users.User, []string, error) {
	user, err := state.GetUserByUsername(username)
	if err != nil {
		return users.User{}, nil, fmt.Errorf("user %s not found", username)
	}
	version := user.Version
	updateUserScopes(&user)
	updateSourcePermissions(&user)
	if user.Version != version {
		return user, []string{"backendScopes", "permissions", "version"}, nil
	}
	return user, nil, nil
}

func loadUserAndSource(username, sourceKey string) (users.User, []string, users.SourceInfo, error) {
	user, migrated, err := loadUserForScopeEdit(username)
	if err != nil {
		return users.User{}, nil, users.SourceInfo{}, err
	}
	source, ok := users.ResolveSourceKey(sourceKey)
	if !ok {
		return users.User{}, nil, users.SourceInfo{}, fmt.Errorf("invalid source name: %s", sourceKey)
	}
	return user, migrated, source, nil
}

func formatSourcePermissions(perms users.SourceFilePermissions) string {
	names := settings.GrantedSourcePermissionFlags(perms)
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ",")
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
	config.Server.Sources[0].Config.DefaultPermissions = settings.NormalizeSourceFilePermissions(users.SourceFilePermissions{
		View:     true,
		Download: true,
		Modify:   modifyDefault,
		Create:   modifyDefault,
		Delete:   modifyDefault,
	})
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
