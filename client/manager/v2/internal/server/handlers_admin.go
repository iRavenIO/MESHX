// Package server provides admin API handlers for the MESHX Manager.
package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/admin"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// adminService is the admin service instance.
// It's lazily initialized on first use.
func (s *Server) getAdminService() *admin.Service {
	if s.adminService == nil {
		s.adminService = admin.NewService(s.db, s.pivAuth)
	}
	return s.adminService
}

// apiError sends an error JSON response.
func apiError(w http.ResponseWriter, statusCode int, message string) {
	jsonResponse(w, statusCode, map[string]interface{}{
		"success": false,
		"error":   message,
	})
}

// apiSuccess sends a success JSON response with data.
func apiSuccess(w http.ResponseWriter, data interface{}) {
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    data,
	})
}

// handleAPIAdminKeyStatus returns the current YubiKey status.
func (s *Server) handleAPIAdminKeyStatus(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	status, err := svc.DetectYubiKey()
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to detect YubiKey: "+err.Error())
		return
	}

	apiSuccess(w, status)
}

// handleAPIAdminKeysList returns the list of registered admin keys.
func (s *Server) handleAPIAdminKeysList(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	// Check if revoked keys should be included
	includeRevoked := r.URL.Query().Get("include_revoked") == "true"

	keys, err := svc.KeyStore().List(includeRevoked)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to list admin keys: "+err.Error())
		return
	}

	apiSuccess(w, map[string]interface{}{
		"keys": keys,
	})
}

// handleAPIAdminKeyGet returns a specific admin key.
func (s *Server) handleAPIAdminKeyGet(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	// Extract key ID from path: /api/admin/keys/{keyID}
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) < 5 {
		apiError(w, http.StatusBadRequest, "Missing key ID")
		return
	}
	keyID := parts[4]

	key, err := svc.KeyStore().Get(keyID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to get admin key: "+err.Error())
		return
	}
	if key == nil {
		apiError(w, http.StatusNotFound, "Admin key not found")
		return
	}

	apiSuccess(w, key)
}

// handleAPIAdminKeyRegister registers a new admin key from the connected YubiKey.
func (s *Server) handleAPIAdminKeyRegister(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	var req admin.RegisterYubiKeyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}

	if req.PIN == "" {
		apiError(w, http.StatusBadRequest, "PIN is required")
		return
	}

	key, err := svc.RegisterYubiKey(&req)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to register key: "+err.Error())
		return
	}

	apiSuccess(w, key)
}

// handleAPIAdminKeySetPrimary sets a key as the primary admin key.
func (s *Server) handleAPIAdminKeySetPrimary(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	// Extract key ID from path
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) < 6 {
		apiError(w, http.StatusBadRequest, "Missing key ID")
		return
	}
	keyID := parts[4]

	if err := svc.KeyStore().SetPrimary(keyID); err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to set primary key: "+err.Error())
		return
	}

	apiSuccess(w, map[string]string{"message": "Key set as primary"})
}

// handleAPIAdminKeyRevoke revokes an admin key.
func (s *Server) handleAPIAdminKeyRevoke(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	// Extract key ID from path
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) < 6 {
		apiError(w, http.StatusBadRequest, "Missing key ID")
		return
	}
	keyID := parts[4]

	var req struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}

	if req.Reason == "" {
		apiError(w, http.StatusBadRequest, "Reason is required")
		return
	}

	if err := svc.KeyStore().Revoke(keyID, req.Reason); err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to revoke key: "+err.Error())
		return
	}

	apiSuccess(w, map[string]string{"message": "Key revoked"})
}

// handleAPIAdminArtifactsList returns the list of admin artifacts.
func (s *Server) handleAPIAdminArtifactsList(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	filter := store.AdminArtifactFilter{}

	// Parse query params
	if t := r.URL.Query().Get("type"); t != "" {
		filter.ArtifactType = store.AdminArtifactType(t)
	}
	if nodeID := r.URL.Query().Get("node_id"); nodeID != "" {
		filter.NodeID = nodeID
	}
	if status := r.URL.Query().Get("status"); status != "" {
		filter.Status = status
	}

	artifacts, err := svc.ArtifactStore().List(filter)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to list artifacts: "+err.Error())
		return
	}

	apiSuccess(w, map[string]interface{}{
		"artifacts": artifacts,
	})
}

// handleAPIAdminArtifactGet returns a specific admin artifact.
func (s *Server) handleAPIAdminArtifactGet(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	// Extract artifact ID from path
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) < 5 {
		apiError(w, http.StatusBadRequest, "Missing artifact ID")
		return
	}
	artifactID := parts[4]

	artifact, err := svc.ArtifactStore().Get(artifactID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to get artifact: "+err.Error())
		return
	}
	if artifact == nil {
		apiError(w, http.StatusNotFound, "Artifact not found")
		return
	}

	apiSuccess(w, artifact)
}

// handleAPIAdminArtifactVerify verifies the signature on an artifact.
func (s *Server) handleAPIAdminArtifactVerify(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	// Extract artifact ID from path
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) < 6 {
		apiError(w, http.StatusBadRequest, "Missing artifact ID")
		return
	}
	artifactID := parts[4]

	valid, err := svc.VerifyArtifact(artifactID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to verify artifact: "+err.Error())
		return
	}

	apiSuccess(w, map[string]bool{"valid": valid})
}

// handleAPIAdminAddNode creates an AddNode artifact.
func (s *Server) handleAPIAdminAddNode(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	var req admin.CreateAddNodeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}

	// Validate required fields
	if req.NodeID == "" {
		apiError(w, http.StatusBadRequest, "node_id is required")
		return
	}
	if req.Role == "" {
		apiError(w, http.StatusBadRequest, "role is required")
		return
	}
	if req.PIN == "" {
		apiError(w, http.StatusBadRequest, "pin is required for signing")
		return
	}

	artifact, err := svc.CreateAddNodeArtifact(&req)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to create artifact: "+err.Error())
		return
	}

	apiSuccess(w, artifact)
}

// handleAPIAdminRevokeNode creates a RevokeNode artifact.
func (s *Server) handleAPIAdminRevokeNode(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	var req admin.CreateRevokeNodeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}

	// Validate required fields
	if req.NodeID == "" {
		apiError(w, http.StatusBadRequest, "node_id is required")
		return
	}
	if req.Reason == "" {
		apiError(w, http.StatusBadRequest, "reason is required")
		return
	}
	if req.PIN == "" {
		apiError(w, http.StatusBadRequest, "pin is required for signing")
		return
	}

	artifact, err := svc.CreateRevokeNodeArtifact(&req)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to create artifact: "+err.Error())
		return
	}

	apiSuccess(w, artifact)
}

// handleAPIAdminAuditList returns the admin audit log.
func (s *Server) handleAPIAdminAuditList(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	filter := store.AdminAuditFilter{}

	// Parse query params
	if t := r.URL.Query().Get("artifact_type"); t != "" {
		filter.ArtifactType = t
	}
	if keyID := r.URL.Query().Get("admin_key_id"); keyID != "" {
		filter.AdminKeyID = keyID
	}
	if action := r.URL.Query().Get("action"); action != "" {
		filter.Action = action
	}

	entries, err := svc.AuditStore().List(filter)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to list audit entries: "+err.Error())
		return
	}

	apiSuccess(w, map[string]interface{}{
		"entries": entries,
	})
}

// handleAPIAdminAuditVerify verifies the integrity of the audit log.
func (s *Server) handleAPIAdminAuditVerify(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	result, err := svc.AuditStore().VerifyChain()
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to verify audit log: "+err.Error())
		return
	}

	apiSuccess(w, result)
}

// handleAPIAdminAuditExport exports the audit log in human-readable format.
func (s *Server) handleAPIAdminAuditExport(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	export, err := svc.GetAuditLogExport()
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to export audit log: "+err.Error())
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"meshx-admin-audit-%s.txt\"",
		time.Now().UTC().Format("20060102-150405")))
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(export))
}

// handleAPIAdminEpochStatus returns the current epoch for all artifact types.
func (s *Server) handleAPIAdminEpochStatus(w http.ResponseWriter, r *http.Request) {
	svc := s.getAdminService()

	artifactTypes := []store.AdminArtifactType{
		store.AdminArtifactAddNode,
		store.AdminArtifactRevokeNode,
		store.AdminArtifactUpdateNodePolicy,
		store.AdminArtifactUpdateGlobalPolicy,
		store.AdminArtifactSeedList,
		store.AdminArtifactAdminKeyRotation,
	}

	epochs := make(map[string]int64)
	for _, t := range artifactTypes {
		epoch, err := svc.ArtifactStore().CurrentEpoch(t)
		if err == nil {
			epochs[string(t)] = epoch
		}
	}

	apiSuccess(w, map[string]interface{}{
		"epochs": epochs,
	})
}
