package middleware

import (
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/common/constant"
)

// TraceMiddleware 追踪中间件
func TraceMiddleware() fiber.Handler {
	return func(c fiber.Ctx) error {
		traceID := uuid.New().String()

		c.Locals(constant.CtxKeyTraceID, traceID)

		c.Set(constant.HTTPHeaderTraceID, traceID)

		return c.Next()
	}
}
