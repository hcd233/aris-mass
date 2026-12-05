package port

import (
	"context"
	"io"
)

// GoogleRelay transfers ownership of the upstream body to the caller.
type GoogleRelay struct {
	Cancel      context.CancelFunc
	Status      int
	ContentType string
	Body        io.ReadCloser
}
