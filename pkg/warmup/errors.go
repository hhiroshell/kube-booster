package warmup

// PermanentError marks a transport error that cannot recover during the warmup
// window, such as a failed gRPC reflection lookup or an invalid target. When a
// Sender returns a PermanentError in Response.Error, WarmupExecutor stops the
// request loop after that attempt instead of retrying the remaining requests.
type PermanentError struct {
	Err error
}

// Error returns the message of the wrapped error.
func (e *PermanentError) Error() string {
	if e == nil || e.Err == nil {
		return "permanent warmup error"
	}
	return e.Err.Error()
}

// Unwrap returns the wrapped error so errors.Is and errors.As can inspect it.
func (e *PermanentError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}
