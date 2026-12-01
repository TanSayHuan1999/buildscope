package httpapi

import "net/http"

// registerUI wires the server-rendered pages. Stage 1 ships the JSON API
// only; the UI lands in stage 3.
func (s *Server) registerUI(mux *http.ServeMux) {}
