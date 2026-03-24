package main

import (
	"html/template"
	"net/http"
	"sync"

	"github.com/gorilla/sessions"
)

// Application-wide globals and state
var (
	config       Config
	appState     AppState
	templates    *template.Template
	httpClient   *http.Client
	sessionStore sessions.Store
)

// DiskStatus represents the status of a disk for the web interface
// pulled out of main.go for clarity.
type DiskStatus struct {
	Name       string   `json:"name"`
	Identifier string   `json:"identifier"`
	Size       string   `json:"size"`
	MountPoint string   `json:"mountPoint"`
	BrawFiles  []string `json:"brawFiles"`
	Selected   bool     `json:"selected"`
}

// ProcessingTask represents a task that can be performed on the disks
// (also moved from main.go)
type ProcessingTask struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Selected    bool   `json:"selected"`
	Group       int    `json:"group,omitempty"`
}

// ProcessingStatus represents the current status of processing
// (original struct from main.go)
type ProcessingStatus struct {
	InProgress bool   `json:"inProgress"`
	Message    string `json:"message"`
	Progress   int    `json:"progress"`
	Error      string `json:"error"`
}

// AppState stores the current state of the application
// including disks, tasks, and any other dynamic data.
type AppState struct {
	Disks            []DiskStatus        `json:"disks"`
	Tasks            []ProcessingTask    `json:"tasks"`
	ProcessingStatus ProcessingStatus    `json:"processingStatus"`
	MatchingFiles    map[string][]string `json:"matchingFiles"`
	mu               sync.Mutex
}
