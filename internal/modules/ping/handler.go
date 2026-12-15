package ping

import "net/http"

type PingResponse struct {
	Response string `json:"response"`
}

// @Summary Ping
// @Description Returns pong response
// @Tags Health
// @Produce json
// @Success 200 {object} ping.PingResponse
// @Router /ping [get]
func pingHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"response":"pong"}`))
}