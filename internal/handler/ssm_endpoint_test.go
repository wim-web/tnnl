package handler

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/wim-web/tnnl/internal/session_manager"
)

// The SDK builds a real SSM request. Only its destination is recorded.
type ssmEndpointRecorder struct{ url string }

func (r *ssmEndpointRecorder) Do(req *http.Request) (*http.Response, error) {
	r.url = strings.TrimSuffix(req.URL.String(), "/")
	return &http.Response{
		StatusCode: http.StatusOK,
		Body: io.NopCloser(strings.NewReader(
			`{"SessionId":"fixture","StreamUrl":"wss://stream.example","TokenValue":"fixture"}`,
		)),
	}, nil
}

func TestPluginSSMEndpoint(t *testing.T) {
	const (
		profileURL = "https://profile.example/proxy"
		serviceURL = "https://ssm.example:8443/ssm"
		envURL     = "https://env.example"
		regional   = "https://ssm.us-east-1.amazonaws.com"
		fips       = "https://ssm-fips.us-east-1.amazonaws.com"
		dual       = "https://ssm.us-east-1.api.aws"
		fipsDual   = "https://ssm-fips.us-east-1.api.aws"

		services = "endpoint_url = " + profileURL + "\nservices = custom\n" +
			"[services custom]\nssm =\n  endpoint_url = " + serviceURL + "\n" +
			"ecs =\n  endpoint_url = https://ecs.example\n"
	)

	dir := t.TempDir()
	const plugin = `#!/bin/sh
if [ "$1" = --version ]; then
    echo 1.2.889.0
    exit 0
fi
[ "$#" = 6 ] || exit 1
[ "$2" = us-east-1 ] && [ -z "$4" ] && [ "$AWS_PROFILE" = fixture ] || exit 1
printf '%s' "$6" > "$TNNL_TEST_SSM_ENDPOINT"
echo "Port 15432 opened for sessionId fixture."
`
	if err := os.WriteFile(filepath.Join(dir, session_manager.CommandName), []byte(plugin), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("AWS_PROFILE", "fixture")
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", os.DevNull)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	for _, key := range []string{
		"AWS_ENDPOINT_URL", "AWS_ENDPOINT_URL_SSM", "AWS_IGNORE_CONFIGURED_ENDPOINT_URLS",
		"AWS_USE_FIPS_ENDPOINT", "AWS_USE_DUALSTACK_ENDPOINT",
	} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name, profile string
		env           map[string]string
		exec          bool
		wantArg       string
		wantURL       string
		wantError     string
	}{
		{name: "regional default", wantURL: regional},
		{name: "profile URL", profile: "endpoint_url = " + profileURL, wantArg: profileURL, wantURL: profileURL},
		{name: "SSM service profile", profile: services, wantArg: serviceURL, wantURL: serviceURL},
		{
			name: "global environment", env: map[string]string{"AWS_ENDPOINT_URL": envURL},
			wantArg: envURL, wantURL: envURL,
		},
		{
			name: "SSM environment", env: map[string]string{"AWS_ENDPOINT_URL_SSM": envURL},
			wantArg: envURL, wantURL: envURL,
		},
		{
			name: "global environment overrides service profile", profile: services,
			env:     map[string]string{"AWS_ENDPOINT_URL": envURL},
			wantArg: envURL, wantURL: envURL,
		},
		{
			name:    "SSM environment overrides global",
			env:     map[string]string{"AWS_ENDPOINT_URL": envURL, "AWS_ENDPOINT_URL_SSM": serviceURL},
			wantArg: serviceURL, wantURL: serviceURL,
		},
		{
			name: "ignore profile and environment", profile: services,
			env:     map[string]string{"AWS_ENDPOINT_URL_SSM": envURL, "AWS_IGNORE_CONFIGURED_ENDPOINT_URLS": "true"},
			wantURL: regional,
		},
		{
			name:    "profile ignores URL with FIPS",
			profile: "ignore_configured_endpoint_urls = true\nuse_fips_endpoint = true",
			env:     map[string]string{"AWS_ENDPOINT_URL": envURL}, wantURL: fips,
		},
		{name: "dual stack", profile: "use_dualstack_endpoint = true", wantURL: dual},
		{
			name: "FIPS and dual stack with an ignored SSM URL", profile: "use_dualstack_endpoint = true",
			env: map[string]string{
				"AWS_USE_FIPS_ENDPOINT": "true", "AWS_ENDPOINT_URL_SSM": envURL,
				"AWS_IGNORE_CONFIGURED_ENDPOINT_URLS": "true",
			},
			wantURL: fipsDual,
		},
		{
			name: "custom URL with FIPS", profile: services,
			env: map[string]string{"AWS_USE_FIPS_ENDPOINT": "true"}, wantError: "FIPS and custom endpoint",
		},
		{
			name: "custom URL with dual stack", profile: services,
			env: map[string]string{"AWS_USE_DUALSTACK_ENDPOINT": "true"}, wantError: "Dualstack and custom endpoint",
		},
		{name: "ECS exec uses SSM service profile", exec: true, profile: services, wantArg: serviceURL, wantURL: serviceURL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			dir := t.TempDir()
			configPath := filepath.Join(dir, "config")
			if err := os.WriteFile(configPath, []byte("[profile fixture]\nregion = us-east-1\n"+tc.profile+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("AWS_CONFIG_FILE", configPath)
			argPath := filepath.Join(dir, "endpoint")
			t.Setenv("TNNL_TEST_SSM_ENDPOINT", argPath)

			var requests ssmEndpointRecorder
			var events []string
			deps := handlerDependencies(t, &events, newHandlerECS(&events), nil, nil)
			deps.preflight = session_manager.Preflight
			deps.newSSM = productionDependencies().newSSM
			deps.loadConfig = func(ctx context.Context) (aws.Config, error) {
				return config.LoadDefaultConfig(ctx,
					config.WithCredentialsProvider(aws.AnonymousCredentials{}),
					config.WithHTTPClient(&requests),
				)
			}
			ctx := t.Context()
			var err error
			if tc.exec {
				err = execHandler(ctx, validExecHandlerInput(), deps)
			} else {
				err = portForwardHandler(ctx, validPortHandlerInput("15432"), deps)
			}
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("expected SDK endpoint error containing %q, got %v", tc.wantError, err)
				}
				if _, err := os.Stat(argPath); !os.IsNotExist(err) || requests.url != "" {
					t.Fatal("a rejected endpoint reached the transport or plugin")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !tc.exec && requests.url != tc.wantURL {
				t.Fatalf("StartSession URL = %q, want %q", requests.url, tc.wantURL)
			}
			data, err := os.ReadFile(argPath)
			if err != nil {
				t.Fatal(err)
			}
			arg := string(data)
			if arg != tc.wantArg {
				t.Errorf("plugin endpoint argument = %q, want %q", arg, tc.wantArg)
			}

			// Plugin 1.2.889.0 applies argv[6] as BaseEndpoint only when nonempty.
			cfg, err := deps.loadConfig(ctx)
			if err != nil {
				t.Fatal(err)
			}
			client := ssm.NewFromConfig(cfg, func(o *ssm.Options) {
				if arg != "" {
					o.BaseEndpoint = &arg
				}
			})
			requests.url = ""
			if _, err := client.ResumeSession(ctx, &ssm.ResumeSessionInput{SessionId: aws.String("fixture")}); err != nil {
				t.Fatal(err)
			}
			if requests.url != tc.wantURL {
				t.Errorf("ResumeSession URL = %q, want %q", requests.url, tc.wantURL)
			}
		})
	}
}
