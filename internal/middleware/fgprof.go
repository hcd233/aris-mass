package middleware

import (
	"github.com/gofiber/contrib/v3/fgprof"
	"github.com/gofiber/fiber/v3"
)

// FgprofMiddleware fgprof中间件
func FgprofMiddleware() fiber.Handler {
	return fgprof.New()
}
