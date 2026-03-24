package main

import (
	"context"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"net/url"
	"strings"
)

// getUser retrieves the authenticated user from the session cookie.
func getUser(r *http.Request) string {
	if !config.CAS.Enabled {
		return "local-user"
	}

	session, err := sessionStore.Get(r, "auth-session")
	if err != nil {
		return ""
	}

	user, ok := session.Values["user"].(string)
	if !ok {
		return ""
	}
	return user
}

// validateCASTicket performs a direct validation request to the CAS server.
func validateCASTicket(ctx context.Context, ticket string, serviceURL string) (string, error) {
	validationURL := fmt.Sprintf("%s/validate?service=%s&ticket=%s",
		strings.TrimSuffix(config.CAS.ServerURL, "/"),
		url.QueryEscape(serviceURL),
		url.QueryEscape(ticket))

	req, err := http.NewRequestWithContext(ctx, "GET", validationURL, nil)
	if err != nil {
		return "", err
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	response := string(body)
	lines := strings.Split(response, "\n")

	if len(lines) >= 1 && lines[0] == "yes" && len(lines) >= 2 {
		return strings.TrimSpace(lines[1]), nil
	}

	return "", fmt.Errorf("ticket validation failed")
}

// requireAuth wraps handlers, redirecting unauthenticated requests to /login.
func requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !config.CAS.Enabled {
			next(w, r)
			return
		}

		user := getUser(r)
		if user != "" {
			next(w, r)
			return
		}

		// CAS ticket handling
		ticket := r.URL.Query().Get("ticket")
		if ticket != "" {
			serviceURL := config.CAS.ServiceURL + r.URL.Path
			user, err := validateCASTicket(r.Context(), ticket, serviceURL)
			if err != nil {
				log.Printf("Error validating CAS ticket: %v", err)
				http.Redirect(w, r, "/login", http.StatusSeeOther)
				return
			}

			if user != "" {
				session, _ := sessionStore.Get(r, "auth-session")
				session.Values["user"] = user
				session.Save(r, w)

				http.Redirect(w, r, r.URL.Path, http.StatusSeeOther)
				return
			}
		}

		http.Redirect(w, r, "/login", http.StatusSeeOther)
	}
}

// loginHandler begins the CAS login flow.
func loginHandler(w http.ResponseWriter, r *http.Request) {
	if !config.CAS.Enabled {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	returnURL := r.URL.Query().Get("return")
	if returnURL == "" {
		returnURL = "/"
	}

	serviceURL := config.CAS.ServiceURL + returnURL
	casURL := fmt.Sprintf("%s/login?service=%s", strings.TrimSuffix(config.CAS.ServerURL, "/"), url.QueryEscape(serviceURL))

	http.Redirect(w, r, casURL, http.StatusSeeOther)
}

// logoutHandler clears the session and redirects to CAS logout.
func logoutHandler(w http.ResponseWriter, r *http.Request) {
	if config.CAS.Enabled {
		session, _ := sessionStore.Get(r, "auth-session")
		session.Options.MaxAge = -1
		session.Save(r, w)

		casLogoutURL := fmt.Sprintf("%s/logout", strings.TrimSuffix(config.CAS.ServerURL, "/"))
		http.Redirect(w, r, casLogoutURL, http.StatusSeeOther)
	} else {
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}
