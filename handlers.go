package main

import (
	"encoding/json"
	"log"
	"net/http"
)

// indexHandler serves the main page template.
func indexHandler(w http.ResponseWriter, r *http.Request) {
	// Prevent caching of these pages
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")

	user := getUser(r)

	// handle CAS ticket if present and user not yet authenticated
	if config.CAS.Enabled && user == "" {
		ticket := r.URL.Query().Get("ticket")
		if ticket != "" {
			serviceURL := config.CAS.ServiceURL + "/"
			validated, err := validateCASTicket(r.Context(), ticket, serviceURL)
			if err != nil {
				log.Printf("Error validating CAS ticket: %v", err)
				// fall through to landing page
			} else if validated != "" {
				session, _ := sessionStore.Get(r, "auth-session")
				session.Values["user"] = validated
				session.Save(r, w)
				// redirect to remove ticket from URL
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
		}
	}

	if config.CAS.Enabled && user == "" {
		// not authenticated yet – show landing page
		err := templates.ExecuteTemplate(w, "landing.html", nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	// authenticated user – show main interface with name
	data := struct {
		User string
	}{
		User: user,
	}
	err := templates.ExecuteTemplate(w, "index.html", data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// apiDisksHandler returns the current disk status.
func apiDisksHandler(w http.ResponseWriter, r *http.Request) {
	appState.mu.Lock()
	defer appState.mu.Unlock()

	updateDiskStatus()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(appState.Disks)
}

// apiTasksHandler returns the available tasks.
func apiTasksHandler(w http.ResponseWriter, r *http.Request) {
	appState.mu.Lock()
	defer appState.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(appState.Tasks)
}

// apiStatusHandler returns the current processing status.
func apiStatusHandler(w http.ResponseWriter, r *http.Request) {
	appState.mu.Lock()
	defer appState.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(appState.ProcessingStatus)
}

// apiMatchingFilesHandler returns the matched files map.
func apiMatchingFilesHandler(w http.ResponseWriter, r *http.Request) {
	appState.mu.Lock()
	defer appState.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(appState.MatchingFiles)
}

// apiStartProcessingHandler begins processing of selected disks and tasks.
func apiStartProcessingHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var requestData struct {
		SelectedDisks []string `json:"selectedDisks"`
		SelectedTasks []string `json:"selectedTasks"`
	}

	err := json.NewDecoder(r.Body).Decode(&requestData)
	if err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	appState.mu.Lock()
	for i := range appState.Disks {
		appState.Disks[i].Selected = false
		for _, selectedDisk := range requestData.SelectedDisks {
			if appState.Disks[i].Identifier == selectedDisk {
				appState.Disks[i].Selected = true
				break
			}
		}
	}

	for i := range appState.Tasks {
		appState.Tasks[i].Selected = false
		for _, selectedTask := range requestData.SelectedTasks {
			if appState.Tasks[i].ID == selectedTask {
				appState.Tasks[i].Selected = true
				break
			}
		}
	}

	if !appState.ProcessingStatus.InProgress {
		appState.ProcessingStatus.InProgress = true
		appState.ProcessingStatus.Message = "Starting processing..."
		appState.ProcessingStatus.Progress = 0
		appState.ProcessingStatus.Error = ""
		appState.mu.Unlock()
		go processSelectedDisks()
	} else {
		appState.mu.Unlock()
		http.Error(w, "Processing already in progress", http.StatusConflict)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "started"})
}

// apiFindMatchesHandler computes matching files for selected disks.
func apiFindMatchesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var requestData struct {
		SelectedDisks []string `json:"selectedDisks"`
	}

	err := json.NewDecoder(r.Body).Decode(&requestData)
	if err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	appState.mu.Lock()
	for i := range appState.Disks {
		appState.Disks[i].Selected = false
		for _, selectedDisk := range requestData.SelectedDisks {
			if appState.Disks[i].Identifier == selectedDisk {
				appState.Disks[i].Selected = true
				break
			}
		}
	}

	updateMatchingFiles()
	matches := appState.MatchingFiles
	appState.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(matches)
}
