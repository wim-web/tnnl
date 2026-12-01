package command

import (
	"context"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

func TestSessionCreationRetries(t *testing.T) {
	operations := []struct {
		name  string
		start func(context.Context, aws.Config) (RemoteSession, error)
	}{
		{"ExecuteCommand", func(ctx context.Context, cfg aws.Config) (RemoteSession, error) {
			return StartExecSession(ctx, ecs.NewFromConfig(cfg), ssm.NewFromConfig(cfg), validExecTarget(), "pwd", cfg.Region)
		}},
		{"StartSession", func(ctx context.Context, cfg aws.Config) (RemoteSession, error) {
			return StartPortForwardSession(ctx, ssm.NewFromConfig(cfg), PortTarget{"fixture-target"}, cfg.Region, PORT_FORWARD_DOCUMENT_NAME, nil)
		}},
	}
	dialErr := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("fixture connection refused")}
	proxyDialErr := &net.OpError{Op: "proxyconnect", Net: "tcp", Err: dialErr}
	readErr := &net.OpError{Op: "read", Net: "tcp", Err: io.ErrUnexpectedEOF}
	dnsErr := &net.DNSError{Name: "fixture.invalid", Err: "fixture DNS failure", IsTemporary: true}
	proxyDNSErr := &net.OpError{
		Op:  "proxyconnect",
		Net: "tcp",
		Err: &net.DNSError{Name: "proxy.invalid", Err: "no such host", IsNotFound: true},
	}
	cases := []struct {
		name         string
		beforeSend   bool
		transportErr error
		status       int
		body         string
		wantAttempts int
		wantRequests int
		wantCause    string
		wantUnknown  bool
	}{
		{name: "lost response", transportErr: io.ErrUnexpectedEOF, wantAttempts: 1, wantRequests: 1, wantCause: "unexpected EOF", wantUnknown: true},
		{name: "response read failure", transportErr: readErr, wantAttempts: 1, wantRequests: 1, wantCause: "unexpected EOF", wantUnknown: true},
		{name: "dial failure", beforeSend: true, transportErr: dialErr, wantAttempts: 2, wantCause: "fixture connection refused"},
		{name: "proxy dial failure", beforeSend: true, transportErr: proxyDialErr, wantAttempts: 2, wantCause: "fixture connection refused"},
		{name: "proxy host not found", beforeSend: true, transportErr: proxyDNSErr, wantAttempts: 1, wantCause: "no such host"},
		{name: "DNS failure", beforeSend: true, transportErr: dnsErr, wantAttempts: 2, wantCause: "fixture DNS failure"},
		{name: "throttled", status: 400, body: `{"__type":"ThrottlingException"}`, wantAttempts: 2, wantRequests: 2, wantCause: "ThrottlingException"},
		{name: "HTTP throttle", status: 429, body: `{}`, wantAttempts: 2, wantRequests: 2, wantCause: "429"},
		{name: "service throttle", status: 503, body: `{"__type":"SlowDown"}`, wantAttempts: 2, wantRequests: 2, wantCause: "SlowDown"},
		{name: "gateway timeout", status: 504, body: `{}`, wantAttempts: 1, wantRequests: 1, wantCause: "504", wantUnknown: true},
		{name: "service timeout", status: 400, body: `{"__type":"RequestTimeout"}`, wantAttempts: 1, wantRequests: 1, wantCause: "RequestTimeout", wantUnknown: true},
		{name: "truncated success", status: 200, body: `{`, wantAttempts: 1, wantRequests: 1, wantCause: "deserialization failed", wantUnknown: true},
		{name: "access denied", status: 403, body: `{"__type":"AccessDeniedException"}`, wantAttempts: 1, wantRequests: 1, wantCause: "AccessDeniedException"},
	}
	for _, op := range operations {
		for _, tt := range cases {
			t.Run(op.name+"/"+tt.name, func(t *testing.T) {
				var attempts, requests int
				cfg := sessionRetryTestConfig(func(req *http.Request) (*http.Response, error) {
					if target := req.Header.Get("X-Amz-Target"); !strings.HasSuffix(target, "."+op.name) {
						t.Fatalf("unexpected operation %q", target)
					}
					attempts++
					if tt.beforeSend {
						return nil, tt.transportErr
					}
					if n, err := io.Copy(io.Discard, req.Body); err != nil || n == 0 {
						t.Fatalf("reading fixture request: bytes = %d, error = %v", n, err)
					}
					requests++
					if tt.transportErr != nil {
						return nil, tt.transportErr
					}
					return &http.Response{StatusCode: tt.status, Body: io.NopCloser(strings.NewReader(tt.body))}, nil
				})

				session, err := op.start(t.Context(), cfg)
				if err == nil || session.ID != "" {
					t.Fatalf("session ID = %q, error = %v", session.ID, err)
				}
				if attempts != tt.wantAttempts || requests != tt.wantRequests {
					t.Errorf("attempts/bodies received = %d/%d, want %d/%d", attempts, requests, tt.wantAttempts, tt.wantRequests)
				}
				if !strings.Contains(err.Error(), op.name) || !strings.Contains(err.Error(), tt.wantCause) {
					t.Errorf("error = %v, want operation %q and cause %q", err, op.name, tt.wantCause)
				}
				if tt.transportErr != nil && !errors.Is(err, tt.transportErr) {
					t.Errorf("error = %v, want underlying %v", err, tt.transportErr)
				}
				for _, hint := range []string{"may have created a session", "Check active Session Manager sessions before retrying"} {
					if strings.Contains(err.Error(), hint) != tt.wantUnknown {
						t.Errorf("error = %v, want %q present = %v", err, hint, tt.wantUnknown)
					}
				}
			})
		}
	}
}

func TestSessionCreationRetriesBeforeDispatch(t *testing.T) {
	cfg := sessionRetryTestConfig(func(*http.Request) (*http.Response, error) {
		t.Fatal("sent a session request after credential retrieval failed")
		return nil, nil
	})
	var attempts int
	cfg.Credentials = aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		attempts++
		return aws.Credentials{}, &smithyhttp.RequestSendError{Err: io.ErrUnexpectedEOF}
	})
	_, err := StartPortForwardSession(t.Context(), ssm.NewFromConfig(cfg), PortTarget{"fixture-target"}, cfg.Region, PORT_FORWARD_DOCUMENT_NAME, nil)
	if attempts != 2 || !errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(err.Error(), "may have created a session") {
		t.Fatalf("credential attempts = %d, error = %v, want 2 and the credential failure", attempts, err)
	}
}

func TestSessionCreationRetriesAreOperationScoped(t *testing.T) {
	attempts := map[string]int{}
	cfg := sessionRetryTestConfig(func(req *http.Request) (*http.Response, error) {
		_, op, _ := strings.Cut(req.Header.Get("X-Amz-Target"), ".")
		attempts[op]++
		return nil, io.ErrUnexpectedEOF
	})
	ctx := t.Context()
	ecsClient, ssmClient := ecs.NewFromConfig(cfg), ssm.NewFromConfig(cfg)
	_, _ = StartExecSession(ctx, ecsClient, ssmClient, validExecTarget(), "pwd", cfg.Region)
	_, _ = StartPortForwardSession(ctx, ssmClient, PortTarget{"fixture-target"}, cfg.Region, PORT_FORWARD_DOCUMENT_NAME, nil)
	_, _ = ecsClient.DescribeTasks(ctx, &ecs.DescribeTasksInput{Tasks: []string{"fixture-task"}})
	_, _ = ssmClient.TerminateSession(ctx, &ssm.TerminateSessionInput{SessionId: aws.String("known-fixture-session")})
	want := map[string]int{"ExecuteCommand": 1, "StartSession": 1, "DescribeTasks": 2, "TerminateSession": 2}
	if !maps.Equal(attempts, want) {
		t.Fatalf("attempts = %v, want %v", attempts, want)
	}
}

func sessionRetryTestConfig(do smithyhttp.ClientDoFunc) aws.Config {
	return aws.Config{
		Region:      "us-east-1",
		Credentials: aws.AnonymousCredentials{},
		HTTPClient:  do,
		Retryer: func() aws.Retryer {
			return retry.NewStandard(func(o *retry.StandardOptions) {
				o.MaxAttempts = 2
				o.MaxBackoff = time.Nanosecond
			})
		},
	}
}
