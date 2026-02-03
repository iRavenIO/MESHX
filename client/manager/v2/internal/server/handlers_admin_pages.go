// Package server provides admin page handlers for the MESHX Manager.
package server

import (
	"net/http"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/iRavenIO/MESHX/client/manager/v2/web"
)

// handleAdminKeysPage renders the admin keys management page.
func (s *Server) handleAdminKeysPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	s.renderPageWithFlash(w, r, "pages/admin-keys", web.PageData{
		Title:     "Admin Keys",
		Operator:  operator,
		ActiveNav: "admin-keys",
		Theme:     "dark",
	})
}

// handleAdminArtifactsPage renders the admin artifacts page.
func (s *Server) handleAdminArtifactsPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	s.renderPageWithFlash(w, r, "pages/admin-artifacts", web.PageData{
		Title:     "Admin Artifacts",
		Operator:  operator,
		ActiveNav: "admin-artifacts",
		Theme:     "dark",
	})
}

// handleAdminAuditPage renders the admin audit log page.
func (s *Server) handleAdminAuditPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	s.renderPageWithFlash(w, r, "pages/admin-audit", web.PageData{
		Title:     "Admin Audit Log",
		Operator:  operator,
		ActiveNav: "admin-audit",
		Theme:     "dark",
	})
}

// handleAdminAppliedConfigsPage renders the applied configurations page.
func (s *Server) handleAdminAppliedConfigsPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	s.renderPageWithFlash(w, r, "pages/admin-applied-configs", web.PageData{
		Title:     "Applied Configs",
		Operator:  operator,
		ActiveNav: "admin-applied-configs",
		Theme:     "dark",
	})
}
