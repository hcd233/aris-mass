package query

import "time"

const (
	taskUUIDLength  = 36
	taskUUIDVersion = 4
	streamDuration  = time.Minute
	streamHeartbeat = 10 * time.Second
)
