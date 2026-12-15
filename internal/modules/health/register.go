package health

import "github.com/NikitaBerezhnyj/orbit/internal/core/context"

func init() {
	path, handler := HealthRoute()

	context.RegisterAPI(func(ctx *context.AppContext) {
		ctx.Mux.Handle(path, handler)
	})
}
