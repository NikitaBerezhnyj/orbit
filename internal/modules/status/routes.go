package status

import "net/http"

func StatusRoute() (string, http.Handler) {
	return "/", statusHandler()
}
