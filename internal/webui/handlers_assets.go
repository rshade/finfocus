package webui

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/rshade/finfocus/internal/engine"
)

func (s *Server) registerAssets(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/assets/export", s.handleAssetExport)
}

// handleAssetExport is the dashboard's `finfocus asset export`. It sends the
// bytes the command writes, as a download, so a saved file is the same from
// either place.
func (s *Server) handleAssetExport(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	format, err := engine.ValidateAssetFormat(values.Get("format"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_asset_query", err.Error())
		return
	}
	includeRetired := false
	if raw := values.Get("includeRetired"); raw != "" {
		if includeRetired, err = strconv.ParseBool(raw); err != nil {
			s.writeError(w, http.StatusBadRequest, "invalid_asset_query",
				fmt.Sprintf("invalid includeRetired value %q (use true or false)", raw))
			return
		}
	}
	if s.session == nil || s.session.opts.AssetRegister == nil || !s.session.IsReady() {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "stack resources are loading")
		return
	}
	ctx, done, err := s.session.beginQuery(r.Context())
	if err != nil {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "stack resources are loading")
		return
	}
	register, err := s.session.opts.AssetRegister(ctx, includeRetired)
	done()
	if errors.Is(err, engine.ErrRetiredNeedsState) {
		s.writeError(w, http.StatusBadRequest, "invalid_asset_query", err.Error())
		return
	}
	var document bytes.Buffer
	if err == nil {
		err = engine.WriteAssetRegister(&document, format, register)
	}
	if err != nil {
		s.logger.Warn().Err(err).Str("component", "webui").Str("operation", "asset_export").
			Msg("asset export failed")
		s.writeError(w, http.StatusBadGateway, "assets_unavailable", "asset register unavailable")
		return
	}
	contentType, name := "application/json", "assets.json"
	switch format {
	case engine.AssetFormatCSV:
		contentType, name = "text/csv; charset=utf-8", "assets.csv"
	case engine.AssetFormatCycloneDX:
		contentType, name = "application/vnd.cyclonedx+json; version=1.5", "bom.json"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	if _, err = w.Write(document.Bytes()); err != nil {
		s.logger.Debug().Err(err).Str("component", "webui").Msg("asset export download ended early")
	}
}
