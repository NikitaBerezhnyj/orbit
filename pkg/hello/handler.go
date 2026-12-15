package hello

import (
	"net/http"
)

type HelloResponse struct {
	Message string `json:"message"`
}

// @Summary Say Hello
// @Description Returns a hello message
// @Tags Hello
// @Produce json
// @Success 200 {object} hello.HelloResponse
// @Router /api/hello [get]
func HelloHandler() http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        if r.Method != http.MethodGet {
            http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
            return
        }
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusOK)
        w.Write([]byte(`{"message":"Hello from user route!"}`))
    }
}
