package exec

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/wim-web/tnnl/internal/input"
)

func TestExecCommandWaitDurationLimit(t *testing.T) {
	const maxSeconds int64 = 9_223_372_036
	for _, tt := range []struct {
		name      string
		args      []string
		wantWaits []int64
	}{
		{"flag at limit", []string{"--wait", "9223372036"}, []int64{maxSeconds}},
		{"flag above limit", []string{"--wait", "9223372037"}, nil},
		{"flag whose nanoseconds would wrap positive", []string{"--wait", "20000000000"}, nil},
		{"file at limit", []string{"--input-file", writeExecFixture(t, `{"wait":9223372036}`)}, []int64{maxSeconds}},
		{"file above limit", []string{"--input-file", writeExecFixture(t, `{"wait":9223372037}`)}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var waits []int64
			command := newExecCommand(func(_ context.Context, in input.ExecInput) error {
				waits = append(waits, in.Wait)
				return nil
			})
			command.SetArgs(tt.args)
			err := command.ExecuteContext(t.Context())

			if !slices.Equal(waits, tt.wantWaits) {
				t.Errorf("waits passed to runner = %v, want %v", waits, tt.wantWaits)
			}
			if len(tt.wantWaits) == 0 {
				if err == nil || !strings.Contains(err.Error(), "9223372036") {
					t.Errorf("error = %v, want wait limit of %d seconds", err, maxSeconds)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
