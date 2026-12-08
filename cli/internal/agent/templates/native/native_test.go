package native

import (
	"context"
	"errors"
	"testing"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
)

func TestNativeNotSupported(t *testing.T) {
	out := Executor{}.Execute(context.Background(), &api.AgentJob{}, nil)
	if out.Status != api.JobFailed || !errors.Is(out.Err, ErrNotSupported) {
		t.Fatalf("%+v", out)
	}
}
