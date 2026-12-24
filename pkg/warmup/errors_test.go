package warmup

import (
	"errors"
	"fmt"
	"testing"
)

func TestPermanentError_WrapsCause(t *testing.T) {
	cause := errors.New("reflection unavailable")
	err := &PermanentError{Err: cause}

	if err.Error() != cause.Error() {
		t.Errorf("Error() = %q, want %q", err.Error(), cause.Error())
	}
	if !errors.Is(err, cause) {
		t.Error("errors.Is(permanent error, cause) = false, want true")
	}
	var target *PermanentError
	if !errors.As(fmt.Errorf("wrapped: %w", err), &target) {
		t.Error("errors.As(wrapped permanent error, *PermanentError) = false, want true")
	}
}
