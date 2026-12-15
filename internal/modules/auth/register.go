package auth

import "github.com/NikitaBerezhnyj/orbit/internal/core/context"

func init() {
	for path, handler := range AuthRoutes() {
		context.RegisterAPI(func(ctx *context.AppContext) {
			ctx.Mux.HandleFunc(path, handler)
		})
	}
}
