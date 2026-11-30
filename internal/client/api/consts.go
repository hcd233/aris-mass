package api

import (
	"time"
)

const (
	clientModelsListMaxBodyBytes = 1 << 20
	arisClientHTTPTimeout        = 5 * time.Second

	// 请求动作名，拼进「create/send <action> request」「<action> rejected」错误文案
	actionHealthCheck = "health check"
	actionListModels  = "list models"
	actionCheckAPIKey = "API key check"
)
