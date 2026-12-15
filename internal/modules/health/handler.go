package health

import "net/http"

type HealthResponse struct {
	Status string `json:"status"`
}

// @Summary Health check
// @Description Returns server status
// @Tags Health
// @Produce json
// @Success 200 {object} health.HealthResponse
// @Router /health [get]
func healthHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"ok"}`))
}