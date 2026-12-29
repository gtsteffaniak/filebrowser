package cmd

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func freshCLI() cliRoot {
	return cliRoot{}
}

func newCLIParser(t *testing.T, cli *cliRoot) *kong.Kong {
	t.Helper()
	parser, err := kong.New(cli, kong.Name("filebrowser"), kong.Bind(&cli.Globals))
	require.NoError(t, err)
	return parser
}

func TestParseDefaultServerCommand(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{})
	require.NoError(t, err)
	assert.Equal(t, "run", ctx.Command())
}

func TestParseVersionCommand(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{"version"})
	require.NoError(t, err)
	assert.Equal(t, "version", ctx.Command())
}

func TestParseInitCommand(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{"init"})
	require.NoError(t, err)
	assert.Equal(t, "init", ctx.Command())
}

func TestParseGlobalConfigFlag(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	_, err := parser.Parse([]string{"-c", "/tmp/custom.yaml", "version"})
	require.NoError(t, err)
	assert.Equal(t, "/tmp/custom.yaml", cli.Config)
}

func TestParseUserSetWithPasswordFlag(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{"user", "set", "alice", "--password", "secret", "--admin"})
	require.NoError(t, err)
	assert.Equal(t, "user set <username>", ctx.Command())
	assert.Equal(t, "alice", cli.User.Set.Username)
	assert.True(t, cli.User.Set.Password.Provided)
	assert.Equal(t, "secret", cli.User.Set.Password.Inline)
	assert.True(t, cli.User.Set.Admin)
}

func TestParseUserSetConfigFlagOrder(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	_, err := parser.Parse([]string{"-c", "other.yaml", "user", "set", "bob", "--password", "x"})
	require.NoError(t, err)
	assert.Equal(t, "other.yaml", cli.Config)
}

func TestParseSetBindingAllSources(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{
		"set", "binding",
		"--all-sources", "-g", "Administrators", "--full",
	})
	require.NoError(t, err)
	assert.Equal(t, "set binding", ctx.Command())
	assert.True(t, cli.Set.Binding.AllSources)
	assert.Equal(t, "Administrators", cli.Set.Binding.Group)
	assert.True(t, cli.Set.Binding.Full)
}

func TestParseSetBindingSourceAndMembers(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{
		"set", "binding",
		"-s", "playwright + files", "-g", "staff", "-m", "admin,testuser1",
		"--read", "--download",
	})
	require.NoError(t, err)
	assert.Equal(t, "set binding", ctx.Command())
	assert.Equal(t, "playwright + files", cli.Set.Binding.Source)
	assert.Equal(t, "staff", cli.Set.Binding.Group)
	assert.Equal(t, "admin,testuser1", cli.Set.Binding.Members)
	assert.True(t, cli.Set.Binding.Read)
	assert.True(t, cli.Set.Binding.Download)
	assert.False(t, cli.Set.Binding.Create)
	actions := bindingActions(&cli.Set.Binding, ctx)
	assert.True(t, actions.Read)
	assert.True(t, actions.Download)
	assert.False(t, actions.Create)
	assert.False(t, actions.Modify)
	assert.False(t, actions.Delete)
}

func TestBindingActionsDefaultFull(t *testing.T) {
	actions := bindingActions(&SetBindingCmd{Group: "staff"}, nil)
	assert.True(t, actions.Read)
	assert.True(t, actions.Download)
	assert.True(t, actions.Create)
	assert.True(t, actions.Modify)
	assert.True(t, actions.Delete)
}

func TestParseSetBindingExplicitFalseActions(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{
		"set", "binding", "-s", "files", "-g", "staff", "--read=false",
	})
	require.NoError(t, err)
	actions := bindingActions(&cli.Set.Binding, ctx)
	assert.False(t, actions.Read)
	assert.False(t, actions.Download)
	assert.False(t, actions.Create)
	assert.False(t, actions.Modify)
	assert.False(t, actions.Delete)

	cli = freshCLI()
	parser = newCLIParser(t, &cli)
	ctx, err = parser.Parse([]string{
		"set", "binding", "-s", "files", "-g", "staff",
		"--read=false", "--download=false", "--create=false", "--modify=false", "--delete=false",
	})
	require.NoError(t, err)
	actions = bindingActions(&cli.Set.Binding, ctx)
	assert.False(t, actions.Read)
	assert.False(t, actions.Download)
	assert.False(t, actions.Create)
	assert.False(t, actions.Modify)
	assert.False(t, actions.Delete)
}

func TestParseSetBindingFullFalse(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{
		"set", "binding", "-s", "files", "-g", "staff", "--full=false",
	})
	require.NoError(t, err)
	actions := bindingActions(&cli.Set.Binding, ctx)
	assert.False(t, actions.Read)
	assert.False(t, actions.Download)
}

func TestParseSetBindingMembersPresence(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{"set", "binding", "-s", "files", "-g", "staff", "--read"})
	require.NoError(t, err)
	assert.False(t, kongFlagSet(ctx, "members"))

	cli = freshCLI()
	parser = newCLIParser(t, &cli)
	ctx, err = parser.Parse([]string{"set", "binding", "-s", "files", "-g", "staff", "--members="})
	require.NoError(t, err)
	assert.True(t, kongFlagSet(ctx, "members"))
	assert.Equal(t, "", cli.Set.Binding.Members)
}

func TestParseSetGroupFlags(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{"set", "group", "-n", "staff", "-m", "alice,bob"})
	require.NoError(t, err)
	assert.Equal(t, "set group", ctx.Command())
	assert.Equal(t, "staff", cli.Set.Group.Name)
	assert.Equal(t, "alice,bob", cli.Set.Group.Members)
}

func TestParseSetRuleFlags(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{
		"set", "rule",
		"-s", "access", "-p", "/", "-r", "user", "-v", "admin", "--allow",
	})
	require.NoError(t, err)
	assert.Equal(t, "set rule", ctx.Command())
	assert.Equal(t, "access", cli.Set.Rule.Source)
	assert.Equal(t, "/", cli.Set.Rule.Path)
	assert.Equal(t, "user", cli.Set.Rule.Role)
	assert.Equal(t, "admin", cli.Set.Rule.Value)
	assert.True(t, cli.Set.Rule.Allow)
}

func TestParseLegacySetUser(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{"set", "-u", "alice,secret", "-a"})
	require.NoError(t, err)
	assert.Equal(t, "set", ctx.Command())
	assert.Equal(t, "alice,secret", cli.Set.User)
	assert.True(t, cli.Set.Admin)
}

func TestPasswordFlagResolveInline(t *testing.T) {
	p := passwordFlag{Provided: true, Inline: "inline-pass"}
	got, err := p.resolve(true)
	require.NoError(t, err)
	assert.Equal(t, "inline-pass", got)
}

func TestPasswordFlagResolveStdin(t *testing.T) {
	r, w, err := os.Pipe()
	require.NoError(t, err)
	oldStdin := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = oldStdin })

	_, err = w.WriteString("piped-secret\n")
	require.NoError(t, err)
	require.NoError(t, w.Close())

	p := passwordFlag{Provided: true}
	got, err := p.resolve(false)
	require.NoError(t, err)
	assert.Equal(t, "piped-secret", got)
}

func TestPasswordFlagMissing(t *testing.T) {
	p := passwordFlag{}
	_, err := p.resolve(false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--password is required")
}

func TestPasswordFlagNoInputRequiresInline(t *testing.T) {
	p := passwordFlag{Provided: true}
	_, err := p.resolve(true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--no-input")
}

func TestSplitByMultiple(t *testing.T) {
	assert.Equal(t, []string{"info", "warning", "error"}, SplitByMultiple("info|warning|error"))
}

func TestSetCmdRunSkipsWhenRuleSelected(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{"set", "rule", "-s", "x", "-p", "/", "-r", "all"})
	require.NoError(t, err)
	cli.Set.User = "should-not-run"
	err = cli.Set.Run(ctx)
	require.NoError(t, err)
}

func TestSetCmdRunLegacyUser(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{"set", "-u", "bad"})
	require.NoError(t, err)
	err = cli.Set.Run(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not enough info")
}

func TestPasswordReadAllFromReader(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("  trimmed  \n")
	data, err := io.ReadAll(&buf)
	require.NoError(t, err)
	assert.Equal(t, "trimmed", strings.TrimSpace(string(data)))
}

func TestResolveConfigPathEnvMissingFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	t.Setenv("FILEBROWSER_CONFIG", missing)
	config := ""
	resolveConfigPath(&config)
	assert.Equal(t, missing, config)
	_, err := os.Stat(config)
	assert.Error(t, err)
}

func TestSetupNoInputRejected(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{"setup", "--no-input"})
	require.NoError(t, err)
	err = ctx.Run()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "interactive input")
}

func TestGenerateSetupConfigYAML_MinimalWithComments(t *testing.T) {
	t.Chdir("..")

	cfg := settings.SetDefaults(false)
	cfg.Server.Sources = []*settings.Source{{Path: "/var/lib/files"}}
	cfg.Server.DatabaseV2.Path = "./filebrowser.sqlite"
	cfg.Http.Port = 8080
	cfg.Server.Logging = []settings.LogConfig{
		{Output: "stdout", Levels: "info|warning|error"},
	}

	out, err := generateSetupConfigYAML(&cfg)
	require.NoError(t, err)
	assert.Contains(t, out, "#")
	assert.Contains(t, out, "/var/lib/files")
	assert.Contains(t, out, "8080")
	assert.NotContains(t, out, "FileBrowser Quantum")
	assert.NotContains(t, out, "darkMode")
	assert.NotContains(t, out, "minSearchLength:")
	assert.NotContains(t, out, "frontend:")
	assert.NotContains(t, out, "rules:")
}
