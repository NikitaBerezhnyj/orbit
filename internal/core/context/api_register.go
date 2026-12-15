package context

import "net/http"

type APIRegisterFunc func(ctx *AppContext)

var apiRegisters []APIRegisterFunc

func RegisterAPI(register APIRegisterFunc) {
	apiRegisters = append(apiRegisters, register)
}

func ApplyAPIRegisters(mux *http.ServeMux) {
	ctx := &AppContext{Mux: mux}
	for _, r := range apiRegisters {
		r(ctx)
	}
}
