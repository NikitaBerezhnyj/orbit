package server

import (
	"net/http"

	_ "github.com/NikitaBerezhnyj/orbit/docs"
	_ "github.com/NikitaBerezhnyj/orbit/internal/core/builtin"
	"github.com/NikitaBerezhnyj/orbit/internal/core/context"
	"github.com/NikitaBerezhnyj/orbit/internal/infra/http/swagger"
	_ "github.com/swaggo/files"
)

func Routes() http.Handler {
	mux := http.NewServeMux()

	swagger.SwaggerInit(mux)
	
	context.ApplyAPIRegisters(mux)

	return ApplyMiddleware(mux, LoggingMiddleware)
}