// Package server provides the HTTP server for the MESHX Manager.
package server

import (
	"encoding/json"
	"html/template"
	"net/http"
	"strings"
	"time"
)

// Flash message types
const (
	FlashSuccess = "success"
	FlashError   = "error"
	FlashWarning = "warning"
	FlashInfo    = "info"
)

// FlashMessage represents a flash message to display to the user.
type FlashMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// wantsJSON returns true if the request prefers JSON response.
// This is true when:
// - Query param ?format=json is present
// - Accept header contains application/json
func wantsJSON(r *http.Request) bool {
	// Check query param
	if r.URL.Query().Get("format") == "json" {
		return true
	}

	// Check Accept header
	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "application/json") {
		return true
	}

	return false
}

// setFlash sets a flash message cookie.
func setFlash(w http.ResponseWriter, flashType, message string) {
	flash := FlashMessage{
		Type:    flashType,
		Message: message,
	}
	data, _ := json.Marshal(flash)

	http.SetCookie(w, &http.Cookie{
		Name:     "flash",
		Value:    string(data),
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   60, // 1 minute - should be read on next page load
	})
}

// getFlash retrieves and clears the flash message.
func getFlash(r *http.Request, w http.ResponseWriter) *FlashMessage {
	cookie, err := r.Cookie("flash")
	if err != nil {
		return nil
	}

	// Clear the cookie
	http.SetCookie(w, &http.Cookie{
		Name:     "flash",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})

	var flash FlashMessage
	if err := json.Unmarshal([]byte(cookie.Value), &flash); err != nil {
		return nil
	}

	return &flash
}

// renderErrorPage renders a consistent error page.
func renderErrorPage(w http.ResponseWriter, statusCode int, title, message, detail, backLink string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(statusCode)

	// Determine icon and color based on status code
	iconColor := "red"
	if statusCode >= 400 && statusCode < 500 {
		iconColor = "amber"
	}

	html := `<!DOCTYPE html>
<html lang="en" class="dark">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>` + template.HTMLEscapeString(title) + ` - MESHX Manager</title>
    <script src="https://cdn.tailwindcss.com"></script>
    <script>
        tailwind.config = {
            darkMode: 'class',
            theme: {
                extend: {
                    colors: {
                        primary: { 500: '#3b82f6', 600: '#2563eb', 700: '#1d4ed8' }
                    }
                }
            }
        }
    </script>
</head>
<body class="bg-slate-900 min-h-screen flex items-center justify-center p-4">
    <div class="w-full max-w-md text-center">
        <div class="mb-6">
            <svg class="w-16 h-16 text-` + iconColor + `-500 mx-auto" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"/>
            </svg>
        </div>
        <h1 class="text-2xl font-bold text-white mb-2">` + template.HTMLEscapeString(title) + `</h1>
        <p class="text-slate-400 mb-4">` + template.HTMLEscapeString(message) + `</p>`

	if detail != "" {
		html += `
        <div class="bg-slate-800 rounded-lg p-4 mb-6 text-left">
            <p class="text-sm text-slate-500 font-mono">` + template.HTMLEscapeString(detail) + `</p>
        </div>`
	}

	if backLink != "" {
		html += `
        <a href="` + template.HTMLEscapeString(backLink) + `" class="inline-flex items-center px-4 py-2 bg-primary-600 hover:bg-primary-700 text-white font-medium rounded-lg transition-colors">
            <svg class="w-4 h-4 mr-2" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M10 19l-7-7m0 0l7-7m-7 7h18"/>
            </svg>
            Go Back
        </a>`
	}

	html += `
    </div>
</body>
</html>`

	w.Write([]byte(html))
}

// jsonResponse sends a JSON response.
func jsonResponse(w http.ResponseWriter, statusCode int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(data)
}

// jsonSuccess sends a success JSON response.
func jsonSuccess(w http.ResponseWriter, message string, data map[string]interface{}) {
	if data == nil {
		data = make(map[string]interface{})
	}
	data["success"] = true
	data["message"] = message
	jsonResponse(w, http.StatusOK, data)
}

// jsonCreated sends a created JSON response.
func jsonCreated(w http.ResponseWriter, message string, data map[string]interface{}) {
	if data == nil {
		data = make(map[string]interface{})
	}
	data["success"] = true
	data["message"] = message
	jsonResponse(w, http.StatusCreated, data)
}

// redirect performs a 303 See Other redirect with optional flash message.
func redirect(w http.ResponseWriter, r *http.Request, url string) {
	http.Redirect(w, r, url, http.StatusSeeOther)
}

// redirectWithFlash performs a redirect with a flash message.
func redirectWithFlash(w http.ResponseWriter, r *http.Request, url, flashType, message string) {
	setFlash(w, flashType, message)
	redirect(w, r, url)
}

// respondAction handles the response for an action based on content negotiation.
// For JSON requests: returns JSON response
// For browser requests: redirects with flash message
func respondAction(w http.ResponseWriter, r *http.Request, success bool, message string, redirectURL string, data map[string]interface{}) {
	if wantsJSON(r) {
		if data == nil {
			data = make(map[string]interface{})
		}
		data["success"] = success
		data["message"] = message
		if success {
			jsonResponse(w, http.StatusOK, data)
		} else {
			jsonResponse(w, http.StatusBadRequest, data)
		}
		return
	}

	// Browser response
	flashType := FlashSuccess
	if !success {
		flashType = FlashError
	}
	redirectWithFlash(w, r, redirectURL, flashType, message)
}

// respondError handles error response based on content negotiation.
// For JSON requests: returns JSON error
// For browser requests: renders error page or redirects with flash
func respondError(w http.ResponseWriter, r *http.Request, statusCode int, message, detail, redirectURL string) {
	if wantsJSON(r) {
		jsonResponse(w, statusCode, map[string]interface{}{
			"success": false,
			"error":   message,
			"detail":  detail,
		})
		return
	}

	// Browser response - render error page if no redirect URL
	if redirectURL == "" {
		renderErrorPage(w, statusCode, "Error", message, detail, "/")
		return
	}

	// Redirect with error flash
	redirectWithFlash(w, r, redirectURL, FlashError, message)
}

// healthResponse represents the health check response.
type healthResponse struct {
	Status    string    `json:"status"`
	Time      time.Time `json:"time"`
	Version   string    `json:"version"`
	Build     string    `json:"build"`
	Subsystem struct {
		Database string `json:"database"`
		YubiKey  string `json:"yubikey"`
	} `json:"subsystems"`
}
