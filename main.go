package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gorilla/sessions"
)

func init() {
	config = loadConfig("config.yaml")

	httpClient = &http.Client{Timeout: 2 * time.Second}

	templates = template.Must(template.ParseGlob(filepath.Join("templates", "*.html")))

	appState = AppState{
		Disks: []DiskStatus{},
		Tasks: []ProcessingTask{
			{ID: "import", Name: "Export Student version to Fileshare", Description: "Export matching recordings as plit screen to Fileshare (30 min)", Selected: true, Group: 1},
			{ID: "importToAi", Name: "Export Ai version to Fileshare", Description: "Export matching recordings as split screen to Fileshare (30 min)", Selected: true, Group: 2},
			{ID: "quickFormat", Name: "Quick Format", Description: "Quick format the SSDs after processing, should only be done to SSDs in rotation (5 min)", Selected: false, Group: 3},
			{ID: "erase", Name: "Secure Erase", Description: "Securely erase the SSDs after processing, should be done when returning SSDs to storage (60 min)", Selected: false, Group: 3},
			{ID: "eject", Name: "Eject Drives", Description: "Eject the drives after processing", Selected: false, Group: 3},
		},
		ProcessingStatus: ProcessingStatus{
			InProgress: false,
			Message:    "Ready",
			Progress:   0,
		},
		MatchingFiles: make(map[string][]string),
	}

	if config.CAS.Enabled {
		log.Println("CAS authentication enabled with server:", config.CAS.ServerURL)
	}

	if config.CAS.SessionSecret == "" {
		// Generate a random 32-byte secret
		secret := make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			log.Fatalf("Error generating session secret: %v", err)
		}
		config.CAS.SessionSecret = base64.StdEncoding.EncodeToString(secret)
		log.Println("Generated random session secret (valid for this session only)")
		log.Println("For persistent sessions across restarts, add to config.yaml:")
		log.Printf("  session_secret: %s", config.CAS.SessionSecret)
	}
	sessionStore = sessions.NewCookieStore([]byte(config.CAS.SessionSecret))
}

func main() {
	if err := os.MkdirAll(config.OutputPath, 0755); err != nil {
		log.Fatalf("Error creating output directory: %v", err)
	}

	http.HandleFunc("/login", loginHandler)
	http.HandleFunc("/logout", logoutHandler)

	// root path is handled directly as it has a special landing page
	http.HandleFunc("/", indexHandler)
	http.HandleFunc("/api/disks", requireAuth(apiDisksHandler))
	http.HandleFunc("/api/tasks", requireAuth(apiTasksHandler))
	http.HandleFunc("/api/status", requireAuth(apiStatusHandler))
	http.HandleFunc("/api/matching-files", requireAuth(apiMatchingFilesHandler))
	http.HandleFunc("/api/start-processing", requireAuth(apiStartProcessingHandler))
	http.HandleFunc("/api/find-matches", requireAuth(apiFindMatchesHandler))

	fs := http.FileServer(http.Dir("static"))
	http.Handle("/static/", http.StripPrefix("/static/", fs))

	serverAddr := fmt.Sprintf("%s:%d", config.Server.Host, config.Server.Port)
	log.Printf("Starting server at %s", serverAddr)
	log.Printf("Open http://%s in your browser", serverAddr)

	err := http.ListenAndServe(serverAddr, nil)
	if err != nil {
		log.Fatalf("Error starting server: %v", err)
	}
}
