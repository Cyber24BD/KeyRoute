package server

import (
	"net/http"
	"strings"
	"time"
)

// handleListModels returns the local model catalog: enabled configured models
// plus the virtual "auto" routing model.
func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	models, err := s.opts.Store.ListModels(0)
	if err != nil {
		writeOpenAIError(w, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	data := make([]map[string]any, 0, len(models)+1)
	data = append(data, map[string]any{
		"id":       "auto",
		"object":   "model",
		"created":  s.opts.Started.Unix(),
		"owned_by": "keyroute",
		"keyroute": map[string]any{
			"virtual":     true,
			"auto_routing": true,
		},
	})
	for _, m := range models {
		if !m.Enabled || m.ProviderProtocol == "" {
			continue
		}
		if !providerEnabled(s, m.ProviderID) {
			continue
		}
		data = append(data, map[string]any{
			"id":       m.UpstreamModelID,
			"object":   "model",
			"created":  parseTime(m.CreatedAt),
			"owned_by": providerName(s, m.ProviderID),
			"keyroute": map[string]any{
				"model_id":        m.ID,
				"provider":        m.ProviderName,
				"local_id":        "model:" + itoa(m.ID),
				"context_length":  m.ContextLimit,
				"output_limit":    m.OutputLimit,
				"supports_vision": m.SupportsVision,
				"supports_tools":  m.SupportsTools,
				"thinking":        m.SupportsThinking,
			},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list",
		"data":   data,
	})
}

func (s *Server) handleGetModel(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "model id required")
		return
	}
	if id == "auto" {
		writeJSON(w, http.StatusOK, map[string]any{
			"id": "auto", "object": "model", "created": s.opts.Started.Unix(), "owned_by": "keyroute",
		})
		return
	}
	models, err := s.opts.Store.ListModels(0)
	if err != nil {
		writeOpenAIError(w, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	for _, m := range models {
		if m.Enabled && m.UpstreamModelID == id && providerEnabled(s, m.ProviderID) {
			writeJSON(w, http.StatusOK, map[string]any{
				"id": m.UpstreamModelID, "object": "model", "created": parseTime(m.CreatedAt),
				"owned_by": m.ProviderName,
			})
			return
		}
	}
	writeOpenAIError(w, http.StatusNotFound, "model_not_found", "model not found: "+id)
}

func providerEnabled(s *Server, id int64) bool {
	p, err := s.opts.Store.GetProvider(id)
	return err == nil && p.Enabled
}

func providerName(s *Server, id int64) string {
	p, err := s.opts.Store.GetProvider(id)
	if err != nil {
		return "keyroute"
	}
	return p.Name
}

func parseTime(v string) int64 {
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.Unix()
	}
	return time.Now().Unix()
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
