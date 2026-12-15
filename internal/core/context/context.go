package context

import "net/http"

type AppContext struct {
	Mux *http.ServeMux
	// пізніше можна додати DB, Cache, Logger тощо
}
