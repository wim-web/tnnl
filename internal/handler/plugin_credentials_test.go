package handler

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/wim-web/tnnl/internal/session_manager"
)

const (
	parentCredentialSourceEnv = "TNNL_TEST_PARENT_CREDENTIAL_SOURCE"
	fixtureSessionToken       = "fixture-session-token"
)

func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) != session_manager.CommandName {
		os.Exit(m.Run())
	}
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("1.2.889.0")
		return
	}
	if err := checkPluginCredentialSource(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func checkPluginCredentialSource(args []string) error {
	parentSource := os.Getenv(parentCredentialSourceEnv)
	if len(args) != 6 || parentSource == "" {
		return errors.New("expected six plugin arguments and the parent credential source")
	}
	// The plugin's sdkutil.GetDefaultConfig applies a profile option only for a nonempty argument.
	options := []func(*config.LoadOptions) error{config.WithRegion(args[1])}
	if profile := args[3]; profile != "" {
		options = append(options, config.WithSharedConfigProfile(profile))
	}
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx, options...)
	if err != nil {
		return err
	}
	creds, err := cfg.Credentials.Retrieve(ctx)
	if err != nil {
		return err
	}
	if creds.Source != parentSource {
		return fmt.Errorf("plugin provider = %q, tnnl provider = %q", creds.Source, parentSource)
	}
	if args[3] != "" {
		return fmt.Errorf("plugin received explicit profile %q", args[3])
	}
	if creds.Source == config.CredentialsSourceName && creds.SessionToken != fixtureSessionToken {
		return errors.New("plugin did not inherit the fixture session token")
	}
	return nil
}

func TestPluginCredentialSourceMatchesTnnl(t *testing.T) {
	dir := t.TempDir()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(executable, filepath.Join(dir, session_manager.CommandName)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	credentials := filepath.Join(dir, "credentials")
	if err := os.WriteFile(credentials, []byte("[team]\naws_access_key_id=profile-id\naws_secret_access_key=profile-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", credentials)
	t.Setenv("AWS_REGION", handlerRegion)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	for _, key := range []string{
		"AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
		"AWS_ACCESS_KEY", "AWS_SECRET_KEY",
		"AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_CREDENTIALS_FULL_URI",
	} {
		t.Setenv(key, "")
	}

	for _, profileEnv := range []string{"AWS_PROFILE", "AWS_DEFAULT_PROFILE"} {
		t.Run(profileEnv, func(t *testing.T) {
			t.Setenv(profileEnv, "team")
			t.Run("temporary credentials", func(t *testing.T) {
				t.Setenv("AWS_ACCESS_KEY_ID", "env-id")
				t.Setenv("AWS_SECRET_ACCESS_KEY", "env-secret")
				t.Setenv("AWS_SESSION_TOKEN", fixtureSessionToken)
				checkCredentialHandoff(t, "env-id", fixtureSessionToken)
			})
			t.Run("profile only", func(t *testing.T) {
				checkCredentialHandoff(t, "profile-id", "")
			})
		})
	}
}

func checkCredentialHandoff(t *testing.T, wantKey, wantToken string) {
	t.Helper()
	deps := productionDependencies()
	ctx := t.Context()
	cfg, err := deps.loadConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	creds, err := cfg.Credentials.Retrieve(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if creds.AccessKeyID != wantKey || creds.SessionToken != wantToken {
		t.Fatalf("tnnl did not select the expected fixture credentials, provider = %q", creds.Source)
	}
	t.Setenv(parentCredentialSourceEnv, creds.Source)
	plugin, err := deps.preflight(ctx)
	if err != nil {
		t.Fatal(err)
	}
	err = plugin.Run(ctx, session_manager.Invocation{
		Response: session_manager.SessionResponse{SessionID: "s-test", StreamURL: "wss://example.invalid", TokenValue: "fixture"},
		Region:   cfg.Region,
		Target:   "i-test",
	})
	if err != nil {
		t.Fatal(err)
	}
}
