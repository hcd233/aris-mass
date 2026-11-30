package api

import (
	"time"
)

const (
	clientModelsListMaxBodyBytes = 1 << 20
	arisClientHTTPTimeout        = 5 * time.Second
)
