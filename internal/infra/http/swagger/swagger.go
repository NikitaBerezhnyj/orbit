package swagger

import (
	"net/http"

	_ "github.com/NikitaBerezhnyj/orbit/docs"
	_ "github.com/swaggo/files"
	httpSwagger "github.com/swaggo/http-swagger"
)

func SwaggerInit(mux *http.ServeMux) {
	mux.Handle("/swagger/", httpSwagger.Handler(
		httpSwagger.URL("/swagger/doc.json"),
	))
}
