package handler

import (
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/wim-web/tnnl/internal/input"
)

func TestPortForwardDocumentLocalPort(t *testing.T) {
	const (
		direct = "AWS-StartPortForwardingSession"
		remote = "AWS-StartPortForwardingSessionToRemoteHost"
	)
	tests := []struct {
		document   string
		localPort  string
		wantParams map[string][]string
	}{
		{direct, "", map[string][]string{"portNumber": {"5432"}}},
		{direct, "6000", map[string][]string{"portNumber": {"5432"}, "localPortNumber": {"6000"}}},
		{remote, "", map[string][]string{"portNumber": {"3306"}, "host": {"db.internal"}}},
		{remote, "13306", map[string][]string{"portNumber": {"3306"}, "host": {"db.internal"}, "localPortNumber": {"13306"}}},
	}
	for _, tt := range tests {
		t.Run(tt.document+"/localPort="+tt.localPort, func(t *testing.T) {
			ssmClient := &handlerSSM{startOutput: validHandlerStartOutput()}
			deps := handlerDependencies(t, nil, newHandlerECS(nil), ssmClient, &handlerPlugin{})

			in := validPortHandlerInput(tt.localPort)
			var err error
			if tt.document == direct {
				err = portForwardHandler(t.Context(), in, deps)
			} else {
				err = remotePortForwardHandler(t.Context(), input.RemotePortForwardInput{
					EcsParameter:     in.EcsParameter,
					RemotePortNumber: "3306",
					LocalPortNumber:  tt.localPort,
					Host:             "db.internal",
				}, deps)
			}
			if err != nil {
				t.Fatal(err)
			}
			if ssmClient.startCalls != 1 {
				t.Fatalf("StartSession calls = %d, want 1", ssmClient.startCalls)
			}
			if got := aws.ToString(ssmClient.startInput.DocumentName); got != tt.document {
				t.Errorf("StartSession document = %q, want %q", got, tt.document)
			}
			if got := ssmClient.startInput.Parameters; !reflect.DeepEqual(got, tt.wantParams) {
				t.Errorf("StartSession parameters = %v, want %v", got, tt.wantParams)
			}
		})
	}
}
