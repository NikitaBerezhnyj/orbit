package auth

import "net/http"

func AuthRoutes() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"/auth/login":           loginHandler,
		"/auth/register":        registerHandler,
		"/auth/forgot-password": forgotPasswordHandler,
		"/auth/change-password": changePasswordHandler,
	}
}
