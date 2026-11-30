package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/hcd233/aris-mass/internal/common/constant"
)

// CORSMiddleware 跨域中间件
func CORSMiddleware() fiber.Handler {
	return cors.New(cors.Config{
		AllowOrigins:     strings.Split(constant.CORSAllowOrigins, ","),
		AllowMethods:     strings.Split(constant.CORSAllowMethods, ","),
		AllowHeaders:     strings.Split(constant.CORSAllowHeaders, ","),
		ExposeHeaders:    strings.Split(constant.CORSExposeHeaders, ","),
		AllowCredentials: true,
		MaxAge:           int(constant.CORSPreflightMaxAge.Seconds()),
	})
}
