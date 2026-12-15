package hello

import "github.com/NikitaBerezhnyj/orbit/internal/core/context"

func init() {
	path, handler := HelloRoute()

	context.RegisterAPI(func(ctx *context.AppContext) {
		ctx.Mux.Handle(path, handler)
	})
}
