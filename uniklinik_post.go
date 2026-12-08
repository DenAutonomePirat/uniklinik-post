package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/template"
	"time"

	"github.com/go-cas/cas"
	"github.com/gorilla/sessions"
	"gopkg.in/yaml.v3"
)

// Config represents the application configuration
type Config struct {
	TemplatePath    string   `yaml:"template_path"`
	KnownDriveNames []string `yaml:"known_drive_names"`
	OutputPath      string   `yaml:"output_path"`
	AIOutputPath    string   `yaml:"ai_output_path"`
	SecureErase     bool     `yaml:"secure_erase"`
	Server          struct {
		Host string `yaml:"host"`
		Port int    `yaml:"port"`
	} `yaml:"server"`
	CAS struct {
		Enabled       bool   `yaml:"enabled"`
		ServerURL     string `yaml:"server_url"`
		ServiceURL    string `yaml:"service_url"`
		SessionSecret string `yaml:"session_secret"`
	} `yaml:"cas"`
}

// Struct to represent disk partition information
type Partition struct {
	Number     string
	Type       string
	Name       string
	Size       string
	Identifier string
	MountPoint string
}

// Struct to represent a disk and its partitions
type Disk struct {
	DeviceID   string
	IsSSD      bool
	Partitions []Partition
}

// DiskStatus represents the status of a disk for the web interface
type DiskStatus struct {
	Name       string   `json:"name"`
	Identifier string   `json:"identifier"`
	Size       string   `json:"size"`
	MountPoint string   `json:"mountPoint"`
	BrawFiles  []string `json:"brawFiles"`
	Selected   bool     `json:"selected"`
}

// ProcessingTask represents a task that can be performed on the disks
type ProcessingTask struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Selected    bool   `json:"selected"`
}

// ProcessingStatus represents the current status of processing
type ProcessingStatus struct {
	InProgress bool   `json:"inProgress"`
	Message    string `json:"message"`
	Progress   int    `json:"progress"` // 0-100
	Error      string `json:"error"`
}

type MatchingRecording struct {
	Files   []string `json:"files"`
	Ready   bool     `json:"ready"`
	Message string   `json:"message"`
}

// AppState represents the current state of the application
type AppState struct {
	Disks            []DiskStatus                 `json:"disks"`
	Tasks            []ProcessingTask             `json:"tasks"`
	ProcessingStatus ProcessingStatus             `json:"processingStatus"`
	MatchingFiles    map[string]MatchingRecording `json:"matchingFiles"`
	mu               sync.Mutex
}

// Global variables
var (
	config       Config
	appState     AppState
	templates    *template.Template
	httpClient   *http.Client
	casClient    *cas.Client
	sessionStore sessions.Store
)

// Initialize the application
func init() {
	// Load configuration
	configFile, err := ioutil.ReadFile("config.yaml")
	if err != nil {
		log.Fatalf("Error reading config file: %v", err)
	}

	err = yaml.Unmarshal(configFile, &config)
	if err != nil {
		log.Fatalf("Error parsing config file: %v", err)
	}
	if config.AIOutputPath == "" && config.OutputPath != "" {
		config.AIOutputPath = filepath.Join(config.OutputPath, "AI")
	}

	// Initialize HTTP client with timeout
	httpClient = &http.Client{
		Timeout: 2 * time.Second,
	}

	// Load templates
	templates = template.Must(template.ParseGlob(filepath.Join("templates", "*.html")))

	// Initialize app state
	appState = AppState{
		Disks: []DiskStatus{},
		Tasks: []ProcessingTask{
			{ID: "import", Name: "Arkiver studenterudgave", Description: "Denne vælges altid. Hvis eksporten findes i forvejen, gemmes en ny version.", Selected: true},
			{ID: "importToAi", Name: "Arkiver AI-udgave", Description: "Vælges når der foreligger samtykke til forskning. Eksisterende filer overskrives ikke.", Selected: false},
			{ID: "quickFormat", Name: "Hurtig formatering", Description: "Hurtig formatering af SSD-kortene efter overførsel til arkivet. Anvendes når kortene skal genbruges senere samme dag (ca. 5 min.). Kræver at alle optagelser er arkiveret.", Selected: false},
			{ID: "erase", Name: "Sikker sletning", Description: "Sikker sletning af SSD-kortene efter overførsel til arkivet. Anvendes ved dagens sidste klient inden opbevaring i arkivskabet (ca. 60 min.). Kræver at alle optagelser er arkiveret.", Selected: false},
			{ID: "eject", Name: "Fjern SSD-kort sikkert", Description: "Skub SSD-kortene ud, så de kan fjernes sikkert.", Selected: false},
		},
		ProcessingStatus: ProcessingStatus{
			InProgress: false,
			Message:    "Klar",
			Progress:   0,
		},
		MatchingFiles: make(map[string]MatchingRecording),
	}

	// Initialize CAS authentication if enabled
	if config.CAS.Enabled {
		log.Println("CAS authentication enabled with server: " + config.CAS.ServerURL)
	}

	// Initialize session store
	if config.CAS.SessionSecret == "" {
		config.CAS.SessionSecret = "your-secret-key-change-this"
		log.Println("Warning: Using default session secret. Set session_secret in config.yaml for security.")
	}
	sessionStore = sessions.NewCookieStore([]byte(config.CAS.SessionSecret))
}

// getUser retrieves the authenticated user from session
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

// validateCASTicket validates a CAS ticket by calling the CAS server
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

// requireAuth is middleware that redirects to CAS login if not authenticated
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

		// Check for CAS ticket in query parameters
		ticket := r.URL.Query().Get("ticket")
		if ticket != "" {
			// Validate the ticket with CAS
			serviceURL := config.CAS.ServiceURL + r.URL.Path
			user, err := validateCASTicket(r.Context(), ticket, serviceURL)
			if err != nil {
				log.Printf("Error validating CAS ticket: %v", err)
				http.Redirect(w, r, "/login", http.StatusSeeOther)
				return
			}

			if user != "" {
				// Store user in session
				session, _ := sessionStore.Get(r, "auth-session")
				session.Values["user"] = user
				session.Save(r, w)

				// Redirect to clean URL without ticket
				http.Redirect(w, r, r.URL.Path, http.StatusSeeOther)
				return
			}
		}

		// Not authenticated, redirect to login
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	}
}

// loginHandler initiates CAS login
func loginHandler(w http.ResponseWriter, r *http.Request) {
	if !config.CAS.Enabled {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	// Get the return URL from query parameter or use default
	returnURL := r.URL.Query().Get("return")
	if returnURL == "" {
		returnURL = "/"
	}

	// Build the CAS login URL with service parameter pointing back to us
	serviceURL := config.CAS.ServiceURL + returnURL
	casURL := fmt.Sprintf("%s/login?service=%s", strings.TrimSuffix(config.CAS.ServerURL, "/"), url.QueryEscape(serviceURL))

	http.Redirect(w, r, casURL, http.StatusSeeOther)
}

// logoutHandler handles CAS logout
func logoutHandler(w http.ResponseWriter, r *http.Request) {
	if config.CAS.Enabled {
		// Clear session
		session, _ := sessionStore.Get(r, "auth-session")
		session.Options.MaxAge = -1
		session.Save(r, w)

		// Redirect to CAS logout
		casLogoutURL := fmt.Sprintf("%s/logout", strings.TrimSuffix(config.CAS.ServerURL, "/"))
		http.Redirect(w, r, casLogoutURL, http.StatusSeeOther)
	} else {
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

// Function to see attached SSD drives with partition information
func getAttachedSSD() ([]Partition, error) {
	// Get list of external disks
	cmd := exec.Command("diskutil", "list", "external", "physical")
	output, err := cmd.Output()

	if err != nil {
		return nil, fmt.Errorf("error executing diskutil: %v", err)
	}

	var externalDisks []string
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "/dev/disk") {
			parts := strings.Fields(line)
			if len(parts) > 0 {
				diskID := strings.TrimPrefix(parts[0], "/dev/")
				externalDisks = append(externalDisks, diskID)
			}
		}
	}

	var ssdDisks []Disk
	// For each disk, check if it's an SSD and get its partitions
	for _, diskID := range externalDisks {
		infoCmd := exec.Command("diskutil", "info", diskID)
		infoOutput, err := infoCmd.Output()
		if err != nil {
			return nil, fmt.Errorf("error getting info for disk %s: %v", diskID, err)
		}

		info := string(infoOutput)

		// Check if it's an SSD
		if isSSD(info) {
			// Create a disk object
			disk := Disk{
				DeviceID: diskID,
				IsSSD:    true,
			}

			// Get partition information
			partCmd := exec.Command("diskutil", "list", "/dev/"+diskID)
			partOutput, err := partCmd.Output()
			if err != nil {
				return nil, fmt.Errorf("error getting partitions for disk %s: %v", diskID, err)
			}

			// Parse partitions
			disk.Partitions = parsePartitions(string(partOutput))

			// Add mount point information to each partition
			for i := range disk.Partitions {
				if disk.Partitions[i].Identifier != "" {
					mountInfoCmd := exec.Command("diskutil", "info", disk.Partitions[i].Identifier)
					mountOutput, err := mountInfoCmd.Output()
					if err != nil {
						return nil, fmt.Errorf("error getting mount info for partition %s: %v", disk.Partitions[i].Identifier, err)
					}
					disk.Partitions[i].MountPoint = extractValue(string(mountOutput), "Mount Point")
				}
			}

			ssdDisks = append(ssdDisks, disk)
		}
	}
	var allPartitions []Partition
	for _, disk := range ssdDisks {
		allPartitions = append(allPartitions, disk.Partitions...)

	}

	return allPartitions, nil
}

// Parse partitions from diskutil list output
func parsePartitions(output string) []Partition {
	var partitions []Partition
	var inPartitionSection bool

	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		line := scanner.Text()
		line = strings.TrimSpace(line)

		// Skip empty lines
		if line == "" {
			continue
		}

		// Check if we've reached the partition section
		if strings.Contains(line, "#:") && strings.Contains(line, "TYPE") {
			inPartitionSection = true
			continue
		}

		if inPartitionSection {
			fields := strings.Fields(line)

			// Make sure we have enough fields
			if len(fields) >= 5 {
				// The first field should be the partition number with a colon
				partNum := strings.TrimSuffix(fields[0], ":")

				// Type is the second column (may need to handle multi-word types)
				partType := fields[1]

				// Name and size may have variable positions depending on if Type has multiple words
				// This is a simplified approach and might need adjustment
				var partName, partSize, partIdentifier string

				// The last field is always the identifier
				partIdentifier = fields[len(fields)-1]

				// The second-to-last field is always the size
				partSize = fields[len(fields)-2]

				// Everything in between is the name (might be empty)
				if len(fields) > 3 {
					nameFields := fields[2 : len(fields)-2]
					partName = strings.Join(nameFields, " ")
				}

				partitions = append(partitions, Partition{
					Number:     partNum,
					Type:       partType,
					Name:       partName,
					Size:       partSize,
					Identifier: partIdentifier,
				})
			}
		}
	}

	return partitions
}

// isSSD checks if the disk info indicates an SSD
func isSSD(info string) bool {
	lower := strings.ToLower(info)
	return strings.Contains(lower, "solid state") ||
		strings.Contains(lower, "ssd") ||
		(strings.Contains(lower, "medium type:") && !strings.Contains(lower, "medium type: rotational"))
}

// extractValue extracts a value for a given key from diskutil info output
func extractValue(info, key string) string {
	scanner := bufio.NewScanner(strings.NewReader(info))
	for scanner.Scan() {
		line := scanner.Text()
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, key+":") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				return strings.TrimSpace(parts[1])
			}
			return ""
		}
	}
	return ""
}
func (p *Partition) GetBrawFiles() ([]string, error) {
	var brawFiles []string
	if p.MountPoint != "" {
		dirls, err := os.ReadDir(p.MountPoint)
		if err != nil {
			return nil, err
		} else {
			// only print .braw files ignore ._ files
			for _, d := range dirls {
				if !d.IsDir() && strings.HasSuffix(d.Name(), ".braw") && !strings.HasPrefix(d.Name(), "._") {
					brawFiles = append(brawFiles, fmt.Sprintf("%+v/%s", p.MountPoint, d.Name()))
				}
			}
		}
	}
	return brawFiles, nil
}

func (p *Partition) Unmount() error {
	cmd := exec.Command("diskutil", "unmount", p.Identifier)
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("error unmounting partition %s: %v", p.Identifier, err)
	}
	return nil
}

// Get mounted volumes using the simpler os.ReadDir approach
func getMountedVolumes() (map[string]string, error) {
	entries, err := os.ReadDir("/Volumes")
	if err != nil {
		return nil, err
	}

	// Map of volume name to volume path
	volumes := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() {
			volumes[entry.Name()] = "/Volumes/" + entry.Name()
		}
	}
	return volumes, nil
}

// HTTP Handlers

// indexHandler serves the main page
func indexHandler(w http.ResponseWriter, r *http.Request) {
	err := templates.ExecuteTemplate(w, "index.html", nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// apiDisksHandler returns the current disk status
func apiDisksHandler(w http.ResponseWriter, r *http.Request) {
	appState.mu.Lock()
	defer appState.mu.Unlock()

	// Update disk status before returning
	updateDiskStatus()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(appState.Disks)
}

// apiTasksHandler returns the available tasks
func apiTasksHandler(w http.ResponseWriter, r *http.Request) {
	appState.mu.Lock()
	defer appState.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(appState.Tasks)
}

// apiStatusHandler returns the current processing status
func apiStatusHandler(w http.ResponseWriter, r *http.Request) {
	appState.mu.Lock()
	defer appState.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(appState.ProcessingStatus)
}

// apiMatchingFilesHandler returns the current matching files
func apiMatchingFilesHandler(w http.ResponseWriter, r *http.Request) {
	appState.mu.Lock()
	defer appState.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(appState.MatchingFiles)
}

func validateSelectedDiskIDs(selectedIDs []string, disks []DiskStatus) (map[string]struct{}, error) {
	selected := make(map[string]struct{}, len(selectedIDs))
	for _, identifier := range selectedIDs {
		if strings.TrimSpace(identifier) == "" {
			return nil, fmt.Errorf("Vælg præcis to forskellige SSD-kort.")
		}
		if _, exists := selected[identifier]; exists {
			return nil, fmt.Errorf("Vælg præcis to forskellige SSD-kort.")
		}
		selected[identifier] = struct{}{}
	}
	if len(selected) != 2 {
		return nil, fmt.Errorf("Vælg præcis to forskellige SSD-kort.")
	}

	available := make(map[string]struct{}, len(disks))
	for _, disk := range disks {
		if _, requested := selected[disk.Identifier]; requested {
			available[disk.Identifier] = struct{}{}
		}
	}
	if len(available) != 2 {
		return nil, fmt.Errorf("De valgte SSD-kort blev ikke fundet. Scan efter kortene igen.")
	}

	return selected, nil
}

func setSelectedDisks(selectedIDs []string) error {
	selected, err := validateSelectedDiskIDs(selectedIDs, appState.Disks)
	if err != nil {
		return err
	}
	for i := range appState.Disks {
		_, appState.Disks[i].Selected = selected[appState.Disks[i].Identifier]
	}
	return nil
}

// apiStartProcessingHandler starts the processing of selected disks and tasks
func apiStartProcessingHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Metoden er ikke tilladt.", http.StatusMethodNotAllowed)
		return
	}

	// Parse request body
	var requestData struct {
		SelectedDisks     []string `json:"selectedDisks"`
		SelectedTasks     []string `json:"selectedTasks"`
		SelectedRecording string   `json:"selectedRecording"`
	}

	err := json.NewDecoder(r.Body).Decode(&requestData)
	if err != nil {
		http.Error(w, "Ugyldigt indhold i forespørgslen.", http.StatusBadRequest)
		return
	}

	// Update selected disks
	appState.mu.Lock()
	if err := setSelectedDisks(requestData.SelectedDisks); err != nil {
		appState.mu.Unlock()
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Update selected tasks
	for i := range appState.Tasks {
		appState.Tasks[i].Selected = false
		for _, selectedTask := range requestData.SelectedTasks {
			if appState.Tasks[i].ID == selectedTask {
				appState.Tasks[i].Selected = true
				break
			}
		}
	}

	archiveSelected := false
	for _, task := range appState.Tasks {
		if task.Selected && (task.ID == "import" || task.ID == "importToAi") {
			archiveSelected = true
			break
		}
	}
	if archiveSelected {
		recording, ok := appState.MatchingFiles[requestData.SelectedRecording]
		if !ok || !recording.Ready {
			appState.mu.Unlock()
			http.Error(w, "Vælg et komplet optagelsespar før arkivering.", http.StatusBadRequest)
			return
		}
	}

	// Start processing in a goroutine
	if !appState.ProcessingStatus.InProgress {
		appState.ProcessingStatus.InProgress = true
		appState.ProcessingStatus.Message = "Starter behandlingen..."
		appState.ProcessingStatus.Progress = 0
		appState.ProcessingStatus.Error = ""
		appState.mu.Unlock()

		go processSelectedDisks(requestData.SelectedRecording)
	} else {
		appState.mu.Unlock()
		http.Error(w, "En behandling er allerede i gang.", http.StatusConflict)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "started"})
}

// updateDiskStatus updates the disk status in the app state
func updateDiskStatus() {
	// Get attached SSD partitions
	partitions, err := getAttachedSSD()
	if err != nil {
		log.Printf("Error getting attached SSDs: %v", err)
		return
	}

	// Select only partitions that have a mount point
	var mountedPartitions []Partition
	for _, p := range partitions {
		if p.MountPoint != "" {
			mountedPartitions = append(mountedPartitions, p)
		}
	}

	// Update app state with new disk status
	appState.Disks = []DiskStatus{}
	for _, p := range mountedPartitions {
		brawFiles, _ := p.GetBrawFiles()

		disk := DiskStatus{
			Name:       p.Name,
			Identifier: p.Identifier,
			Size:       p.Size,
			MountPoint: p.MountPoint,
			BrawFiles:  brawFiles,
			Selected:   false,
		}

		appState.Disks = append(appState.Disks, disk)
	}

	// Update matching files
	updateMatchingFiles()
}

// updateMatchingFiles finds matching BRAW files between selected disks
func updateMatchingFiles() {
	// Get selected disks
	var selectedPartitions []Partition
	for _, disk := range appState.Disks {
		if disk.Selected {
			for _, p := range getPartitionByIdentifier(disk.Identifier) {
				selectedPartitions = append(selectedPartitions, p)
			}
		}
	}

	// Find matching recordings
	matches, err := findMatchingRecordings(selectedPartitions)
	if err != nil {
		log.Printf("Error finding matching recordings: %v", err)
		return
	}

	appState.MatchingFiles = matches
}

// getPartitionByIdentifier returns a partition by its identifier
func getPartitionByIdentifier(identifier string) []Partition {
	partitions, err := getAttachedSSD()
	if err != nil {
		log.Printf("Error getting attached SSDs: %v", err)
		return nil
	}

	var result []Partition
	for _, p := range partitions {
		if p.Identifier == identifier {
			result = append(result, p)
		}
	}

	return result
}

// findMatchingRecordings groups BRAW files into pairs by their filename prefix.
func findMatchingRecordings(partitions []Partition) (map[string]MatchingRecording, error) {
	groupedFiles := make(map[string][]string)
	for _, p := range partitions {
		brawFiles, err := p.GetBrawFiles()
		if err != nil {
			log.Printf("Error getting BRAW files for partition %s: %v", p.Identifier, err)
			continue
		}

		for _, brawFile := range brawFiles {
			recordingID, _, validName := recordingFileParts(brawFile)
			if !validName {
				recordingID = strings.TrimSuffix(filepath.Base(brawFile), filepath.Ext(brawFile))
			}
			groupedFiles[recordingID] = append(groupedFiles[recordingID], brawFile)
		}
	}

	matches := make(map[string]MatchingRecording, len(groupedFiles))
	for recordingID, files := range groupedFiles {
		sort.Strings(files)
		ready, message := validateRecordingPair(files)
		matches[recordingID] = MatchingRecording{
			Files:   files,
			Ready:   ready,
			Message: message,
		}
	}

	return matches, nil
}

func recordingFileParts(sourcePath string) (recordingID, cameraID string, valid bool) {
	filename := strings.TrimSuffix(filepath.Base(sourcePath), filepath.Ext(sourcePath))
	separator := strings.LastIndex(filename, "_")
	if separator <= 0 || separator == len(filename)-1 {
		return filename, "", false
	}

	recordingID = filename[:separator]
	cameraID = filename[separator+1:]
	parts := strings.Split(recordingID, "_")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" || parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." {
		return recordingID, cameraID, false
	}

	return recordingID, cameraID, true
}

func validateRecordingPair(files []string) (bool, string) {
	if len(files) < 2 {
		return false, "Der mangler en fil fra det andet kamera."
	}
	if len(files) > 2 {
		return false, "Der er flere end to filer med dette optagelses-ID. Kontroller SSD-kortene."
	}

	firstID, firstCamera, firstValid := recordingFileParts(files[0])
	secondID, secondCamera, secondValid := recordingFileParts(files[1])
	if !firstValid || !secondValid || firstID != secondID {
		return false, "Filnavnene indeholder ikke et gyldigt, ens optagelses-ID."
	}
	if strings.EqualFold(firstCamera, secondCamera) {
		return false, "Begge filer ser ud til at komme fra samme kamera."
	}
	if filepath.Clean(filepath.Dir(files[0])) == filepath.Clean(filepath.Dir(files[1])) {
		return false, "Begge filer ligger på samme SSD-kort."
	}

	return true, ""
}

// processSelectedDisks processes the selected disks with the selected tasks
func processSelectedDisks(selectedRecording string) {
	appState.mu.Lock()
	// Update status
	appState.ProcessingStatus.Message = "Søger efter matchende optagelser..."
	appState.ProcessingStatus.Progress = 10
	appState.mu.Unlock()

	// Get selected disks
	var selectedPartitions []Partition
	appState.mu.Lock()
	for _, disk := range appState.Disks {
		if disk.Selected {
			for _, p := range getPartitionByIdentifier(disk.Identifier) {
				selectedPartitions = append(selectedPartitions, p)
			}
		}
	}
	appState.mu.Unlock()

	// Find matching recordings
	matches, err := findMatchingRecordings(selectedPartitions)
	if err != nil {
		appState.mu.Lock()
		appState.ProcessingStatus.InProgress = false
		appState.ProcessingStatus.Message = "Fejl ved søgning efter matchende optagelser"
		appState.ProcessingStatus.Error = err.Error()
		appState.mu.Unlock()
		return
	}

	appState.mu.Lock()
	appState.MatchingFiles = matches
	appState.ProcessingStatus.Message = "Matchende optagelser fundet"
	appState.ProcessingStatus.Progress = 20
	appState.mu.Unlock()

	// Check which tasks are selected
	var importSelected, importToAiSelected, quickFormatSelected, eraseSelected, ejectSelected bool
	appState.mu.Lock()
	for _, task := range appState.Tasks {
		switch task.ID {
		case "import":
			importSelected = task.Selected
		case "importToAi":
			importToAiSelected = task.Selected
		case "quickFormat":
			quickFormatSelected = task.Selected
		case "erase":
			eraseSelected = task.Selected
		case "eject":
			ejectSelected = task.Selected
		}
	}
	appState.mu.Unlock()

	var selectedFiles []string
	if importSelected || importToAiSelected {
		recording, ok := matches[selectedRecording]
		if !ok || !recording.Ready {
			appState.mu.Lock()
			appState.ProcessingStatus.InProgress = false
			appState.ProcessingStatus.Message = "Den valgte optagelse er ikke længere tilgængelig"
			appState.ProcessingStatus.Error = "Søg efter optagelser igen, og vælg et komplet optagelsespar."
			appState.mu.Unlock()
			return
		}
		selectedFiles = recording.Files
	}

	// Check if any complete recording pairs were found.
	noMatches := true
	for _, recording := range matches {
		if recording.Ready {
			noMatches = false
			break
		}
	}
	if noMatches {
		appState.mu.Lock()
		appState.ProcessingStatus.Message = "Ingen komplette optagelsespar fundet."
		appState.ProcessingStatus.Progress = 30
		appState.mu.Unlock()

		// Set import tasks to false if there are no matches
		importSelected = false
		importToAiSelected = false
	}

	// Run selected import tasks only if matches were found
	if importSelected {
		appState.mu.Lock()
		appState.ProcessingStatus.Message = "Overfører til DaVinci Resolve..."
		appState.ProcessingStatus.Progress = 40
		appState.mu.Unlock()

		err := runPostProcessScript(selectedFiles, config.OutputPath)
		if err != nil {
			appState.mu.Lock()
			appState.ProcessingStatus.Message = "Fejl ved overførsel til DaVinci Resolve"
			appState.ProcessingStatus.Error = err.Error()
			appState.ProcessingStatus.Progress = 50
			appState.ProcessingStatus.InProgress = false
			appState.mu.Unlock()
			return
		} else {
			appState.mu.Lock()
			appState.ProcessingStatus.Message = "Overførsel til DaVinci Resolve fuldført"
			appState.ProcessingStatus.Progress = 60
			appState.mu.Unlock()
		}
	} else if noMatches {
		// Skip to 60% progress if import tasks were skipped
		appState.mu.Lock()
		appState.ProcessingStatus.Progress = 60
		appState.mu.Unlock()
	}

	// Run import to AI task if selected
	if importToAiSelected {
		aiProgress := 40
		if importSelected {
			aiProgress = 65
		}
		appState.mu.Lock()
		appState.ProcessingStatus.Message = "Kopierer filer til AI-arkivet..."
		appState.ProcessingStatus.Progress = aiProgress
		appState.mu.Unlock()
		if err := copyMatchedFilesToAI(selectedFiles, config.AIOutputPath); err != nil {
			appState.mu.Lock()
			appState.ProcessingStatus.InProgress = false
			appState.ProcessingStatus.Message = "Fejl ved kopiering til AI-arkiv"
			appState.ProcessingStatus.Error = err.Error()
			appState.mu.Unlock()
			return
		}

		appState.mu.Lock()
		appState.ProcessingStatus.Message = "Kopiering til AI-arkiv fuldført"
		appState.ProcessingStatus.Progress = aiProgress + 10
		appState.mu.Unlock()
	}

	if (quickFormatSelected || eraseSelected) && hasUnprocessedRecordings(matches, selectedRecording, importSelected || importToAiSelected) {
		appState.mu.Lock()
		appState.ProcessingStatus.InProgress = false
		appState.ProcessingStatus.Message = "Formatering og sletning afbrudt"
		appState.ProcessingStatus.Error = "Der er stadig optagelser på de valgte SSD-kort, som ikke er arkiveret. Arkiver alle optagelsessæt først, eller fravælg formatering og sletning."
		appState.mu.Unlock()
		return
	}

	// Quick format task
	if quickFormatSelected {
		appState.mu.Lock()
		appState.ProcessingStatus.Message = "Hurtigformaterer SSD-kort..."
		appState.ProcessingStatus.Progress = 70
		appState.mu.Unlock()

		for _, p := range selectedPartitions {
			appState.mu.Lock()
			appState.ProcessingStatus.Message = fmt.Sprintf("Hurtigformaterer SSD-kortet %s...", p.Name)
			appState.mu.Unlock()

			// First unmount
			if err := p.Unmount(); err != nil {
				appState.mu.Lock()
				appState.ProcessingStatus.Message = fmt.Sprintf("Kunne ikke afmontere SSD-kortet %s", p.Name)
				appState.ProcessingStatus.Error = err.Error()
				appState.mu.Unlock()
				continue
			}

			// Perform quick format (erase without secure wipe)
			cmd := exec.Command("diskutil", "eraseVolume", "HFS+", p.Name, p.Identifier)
			err := cmd.Run()
			if err != nil {
				appState.mu.Lock()
				appState.ProcessingStatus.Message = fmt.Sprintf("Fejl ved formatering af SSD-kortet %s", p.Name)
				appState.ProcessingStatus.Error = err.Error()
				appState.mu.Unlock()
			}
		}
	}

	// Secure erase task
	if eraseSelected {
		appState.mu.Lock()
		appState.ProcessingStatus.Message = "Sletter SSD-kort sikkert..."
		appState.ProcessingStatus.Progress = 80
		appState.mu.Unlock()

		for _, p := range selectedPartitions {
			appState.mu.Lock()
			appState.ProcessingStatus.Message = fmt.Sprintf("Sletter SSD-kortet %s...", p.Name)
			appState.mu.Unlock()

			err := secureErasePartition(p)
			if err != nil {
				appState.mu.Lock()
				appState.ProcessingStatus.Message = fmt.Sprintf("Fejl ved sikker sletning af SSD-kortet %s", p.Name)
				appState.ProcessingStatus.Error = err.Error()
				appState.mu.Unlock()
			}
		}
	}

	// Eject task
	if ejectSelected {
		appState.mu.Lock()
		appState.ProcessingStatus.Message = "Skubber SSD-kortene ud..."
		appState.ProcessingStatus.Progress = 90
		appState.mu.Unlock()

		for _, p := range selectedPartitions {
			cmd := exec.Command("diskutil", "eject", p.Identifier)
			err := cmd.Run()
			if err != nil {
				log.Printf("Error ejecting partition %s: %v", p.Name, err)
			} else {
				log.Printf("Ejected partition %s successfully", p.Name)
			}
		}
	}

	// Update final status
	appState.mu.Lock()
	appState.ProcessingStatus.InProgress = false
	appState.ProcessingStatus.Message = "Behandling fuldført"
	appState.ProcessingStatus.Progress = 100
	appState.mu.Unlock()
}

func hasUnprocessedRecordings(matches map[string]MatchingRecording, selectedRecording string, selectedForArchive bool) bool {
	for recordingID, recording := range matches {
		if selectedForArchive && recordingID == selectedRecording {
			continue
		}
		if len(recording.Files) > 0 {
			return true
		}
	}
	return false
}

func copyMatchedFilesToAI(files []string, outputPath string) error {
	if ready, message := validateRecordingPair(files); !ready {
		return fmt.Errorf("%s", message)
	}
	if outputPath == "" {
		return fmt.Errorf("stien til AI-arkivet er ikke konfigureret")
	}

	recordingFolder, err := recordingFolderFromFilename(files[0])
	if err != nil {
		return err
	}
	baseDirectory := filepath.Join(outputPath, recordingFolder)
	var copiedPaths []string
	for _, sourcePath := range files {
		sourceDirectory := filepath.Dir(sourcePath)
		absoluteSourceDirectory, err := filepath.Abs(sourceDirectory)
		if err != nil {
			return rollbackAICopies(copiedPaths, fmt.Errorf("kunne ikke finde stien til kildens SSD: %w", err))
		}
		absoluteOutputPath, err := filepath.Abs(outputPath)
		if err != nil {
			return rollbackAICopies(copiedPaths, fmt.Errorf("kunne ikke finde stien til AI-arkivet: %w", err))
		}
		if strings.EqualFold(filepath.VolumeName(absoluteSourceDirectory), filepath.VolumeName(absoluteOutputPath)) {
			relativeOutput, err := filepath.Rel(absoluteSourceDirectory, absoluteOutputPath)
			if err != nil {
				return rollbackAICopies(copiedPaths, fmt.Errorf("kunne ikke finde stien til AI-arkivet: %w", err))
			}
			if relativeOutput == "." || (relativeOutput != ".." && !strings.HasPrefix(relativeOutput, ".."+string(os.PathSeparator))) {
				return rollbackAICopies(copiedPaths, fmt.Errorf("stien til AI-arkivet %q skal være uden for kildens SSD %q", outputPath, sourceDirectory))
			}
		}
	}

	destinationDirectory, err := nextAvailableVersionDirectory(baseDirectory, files)
	if err != nil {
		return fmt.Errorf("kunne ikke vælge en mappe til AI-arkivet: %w", err)
	}
	if err := os.MkdirAll(destinationDirectory, 0755); err != nil {
		return fmt.Errorf("kunne ikke oprette mappen til AI-arkivet %q: %w", destinationDirectory, err)
	}

	for _, sourcePath := range files {
		destinationPath := filepath.Join(destinationDirectory, filepath.Base(sourcePath))
		if err := copyFileWithoutOverwrite(sourcePath, destinationPath); err != nil {
			return rollbackAICopies(copiedPaths, err)
		}
		copiedPaths = append(copiedPaths, destinationPath)
	}

	return nil
}

func recordingFolderFromFilename(sourcePath string) (string, error) {
	recordingID, _, valid := recordingFileParts(sourcePath)
	if !valid {
		return "", fmt.Errorf("filnavnet %q indeholder ikke et gyldigt optagelses-ID", filepath.Base(sourcePath))
	}
	parts := strings.Split(recordingID, "_")
	return filepath.Join(parts[0], parts[1]), nil
}

func nextAvailableVersionDirectory(baseDirectory string, files []string) (string, error) {
	hasExistingFile := func(directory string) (bool, error) {
		for _, file := range files {
			_, err := os.Lstat(filepath.Join(directory, filepath.Base(file)))
			if err == nil {
				return true, nil
			}
			if !os.IsNotExist(err) {
				return false, err
			}
		}
		return false, nil
	}

	exists, err := hasExistingFile(baseDirectory)
	if err != nil {
		return "", err
	}
	if !exists {
		return baseDirectory, nil
	}

	for version := 2; ; version++ {
		versionDirectory := filepath.Join(baseDirectory, fmt.Sprintf("v%d", version))
		info, err := os.Lstat(versionDirectory)
		if os.IsNotExist(err) {
			return versionDirectory, nil
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			continue
		}
		entries, err := os.ReadDir(versionDirectory)
		if err != nil {
			return "", err
		}
		if len(entries) == 0 {
			return versionDirectory, nil
		}
	}
}

func copyFileWithoutOverwrite(sourcePath, destinationPath string) error {
	source, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("kunne ikke åbne kildeoptagelsen %q: %w", sourcePath, err)
	}
	defer source.Close()

	info, err := source.Stat()
	if err != nil {
		return fmt.Errorf("kunne ikke læse oplysninger om kildeoptagelsen %q: %w", sourcePath, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("kildeoptagelsen %q er ikke en almindelig fil", sourcePath)
	}

	destination, err := os.OpenFile(destinationPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return fmt.Errorf("kunne ikke oprette AI-arkivfilen %q: %w", destinationPath, err)
	}

	if _, err := io.Copy(destination, source); err != nil {
		closeErr := destination.Close()
		removeErr := os.Remove(destinationPath)
		if closeErr != nil || removeErr != nil {
			return fmt.Errorf("kunne ikke kopiere optagelsen %q: %v (fejl ved lukning: %v; fejl ved oprydning: %v)", sourcePath, err, closeErr, removeErr)
		}
		return fmt.Errorf("kunne ikke kopiere optagelsen %q: %w", sourcePath, err)
	}
	if err := destination.Close(); err != nil {
		removeErr := os.Remove(destinationPath)
		if removeErr != nil {
			return fmt.Errorf("kunne ikke lukke AI-arkivfilen %q: %v (fejl ved oprydning: %v)", destinationPath, err, removeErr)
		}
		return fmt.Errorf("kunne ikke lukke AI-arkivfilen %q: %w", destinationPath, err)
	}

	return nil
}

func rollbackAICopies(copiedPaths []string, cause error) error {
	for _, path := range copiedPaths {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("%w; kunne ikke fjerne den delvist kopierede AI-arkivfil %q: %v", cause, path, err)
		}
	}
	return cause
}

// waitForResolveInitialization waits for Resolve to be fully initialized
func waitForResolveInitialization(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	log.Println("Waiting for Resolve to be fully initialized...")

	// Create a temporary log file to monitor Resolve's output
	logFile := filepath.Join(os.TempDir(), "resolve_startup.log")
	cmd := exec.Command("log", "stream", "--predicate", "process == \"Resolve\" OR process CONTAINS \"FusionScript\"")

	// Open the log file for writing
	file, err := os.Create(logFile)
	if err != nil {
		return fmt.Errorf("failed to create log file: %v", err)
	}
	defer file.Close()
	defer os.Remove(logFile)

	cmd.Stdout = file

	// Start the log streaming process
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start log streaming: %v", err)
	}

	// Create a channel to signal when we should stop the log streaming
	done := make(chan struct{})
	defer close(done)

	// Start a goroutine to kill the log streaming process when we're done
	go func() {
		select {
		case <-done:
			cmd.Process.Kill()
		case <-ctx.Done():
			cmd.Process.Kill()
		}
	}()

	// Check for the initialization messages
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			// Read the log file
			content, err := ioutil.ReadFile(logFile)
			if err != nil {
				continue
			}

			logContent := string(content)

			// Check for the initialization messages
			if strings.Contains(logContent, "Accepted new client") &&
				strings.Contains(logContent, "FusionScript Server") &&
				strings.Contains(logContent, "Started") &&
				strings.Contains(logContent, "Host 'Resolve'") &&
				strings.Contains(logContent, "Added") {
				log.Println("Resolve is fully initialized and ready")
				return nil
			}

			// Also check if the API is available as a fallback
			apiCmd := exec.Command("python3", "-c", `
import sys
try:
    sys.path.append("/Library/Application Support/Blackmagic Design/DaVinci Resolve/Developer/Scripting/Modules")
    import DaVinciResolveScript as dvr
    resolve = dvr.scriptapp("Resolve")
    if resolve is not None:
        print("Resolve API is available")
        sys.exit(0)
    sys.exit(1)
except Exception as e:
    sys.exit(1)
`)
			if err := apiCmd.Run(); err == nil {
				log.Println("Resolve API is available")
				return nil
			}

			if time.Now().After(deadline) {
				return fmt.Errorf("timeout waiting for Resolve initialization")
			}
		}
	}
}

// runPostProcessScript runs the post-processing Python script for one recording pair.
func runPostProcessScript(files []string, outputPath string) error {
	if ready, message := validateRecordingPair(files); !ready {
		return fmt.Errorf("%s", message)
	}
	leftPath, rightPath := files[0], files[1]

	// Start Resolve using the supervisor
	supervisor := &ResolveSupervisor{}
	ctx := context.Background()
	if err := supervisor.EnsureRunning(ctx); err != nil {
		return fmt.Errorf("failed to start DaVinci Resolve: %v", err)
	}
	defer supervisor.Stop()

	// Wait for Resolve to be fully initialized
	if err := waitForResolveInitialization(ctx, 60*time.Second); err != nil {
		return fmt.Errorf("failed to wait for Resolve initialization: %v", err)
	}

	cmd := exec.Command("python3", "-u", "post.py", leftPath, rightPath, outputPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("failed to get stdout: %v", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start script: %v", err)
	}

	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		log.Printf("[PYTHON] %s", scanner.Text())
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("error reading output: %v", err)
	}

	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("script error: %v", err)
	}

	return nil
}

// secureErasePartition performs a secure erase on a partition
func secureErasePartition(p Partition) error {
	log.Printf("Performing secure erase on partition %s (%s)...", p.Identifier, p.Name)

	// First unmount the partition
	if err := p.Unmount(); err != nil {
		return fmt.Errorf("error unmounting partition before erase: %v", err)
	}

	// Use diskutil secureErase to perform a secure erase
	// Level 1 = Single-pass zero-fill erase
	cmd := exec.Command("diskutil", "secureErase", "1", p.Identifier)

	// Capture output
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("error performing secure erase: %v\nOutput: %s", err, string(output))
	}

	log.Printf("Secure erase output: %s", string(output))
	return nil
}

// apiFindMatchesHandler finds matching files for the selected disks
func apiFindMatchesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Metoden er ikke tilladt.", http.StatusMethodNotAllowed)
		return
	}

	// Parse request body
	var requestData struct {
		SelectedDisks []string `json:"selectedDisks"`
	}

	err := json.NewDecoder(r.Body).Decode(&requestData)
	if err != nil {
		http.Error(w, "Ugyldigt indhold i forespørgslen.", http.StatusBadRequest)
		return
	}

	// Update selected disks
	appState.mu.Lock()
	if err := setSelectedDisks(requestData.SelectedDisks); err != nil {
		appState.mu.Unlock()
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Find matches for selected disks
	updateMatchingFiles()

	matches := appState.MatchingFiles
	appState.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(matches)
}

// ResolveSupervisor manages the DaVinci Resolve process
type ResolveSupervisor struct {
	pidPath string
	cmd     *exec.Cmd
}

// isRunning checks if the Resolve process is currently running
func (s *ResolveSupervisor) isRunning() bool {
	if s.cmd != nil && s.cmd.Process != nil {
		// Check if process exists
		if err := s.cmd.Process.Signal(syscall.Signal(0)); err == nil {
			return true
		}
	}

	// Check if another instance is running by reading the pid file
	if s.pidPath != "" {
		if data, err := ioutil.ReadFile(s.pidPath); err == nil {
			pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
			if err == nil && pid > 0 {
				// Try to signal the process to see if it's running
				process, err := os.FindProcess(pid)
				if err == nil {
					if err := process.Signal(syscall.Signal(0)); err == nil {
						log.Printf("Found existing Resolve process with PID: %d", pid)
						return true
					}
				}
			}
		}
	}
	return false
}

// takeLock writes the current process PID to the PID file
func (s *ResolveSupervisor) takeLock() error {
	if s.pidPath == "" {
		s.pidPath = filepath.Join(os.TempDir(), "resolve_supervisor.pid")
	}

	// Write current PID to file
	pid := os.Getpid()
	return ioutil.WriteFile(s.pidPath, []byte(fmt.Sprintf("%d", pid)), 0644)
}

// releaseLock removes the PID file
func (s *ResolveSupervisor) releaseLock() error {
	if s.pidPath != "" {
		return os.Remove(s.pidPath)
	}
	return nil
}

// streamAndTag reads from a pipe and logs each line with a tag, flushing immediately
func streamAndTag(reader io.Reader, tag string) {
	scanner := bufio.NewScanner(reader)
	// Set a larger buffer to handle long lines from Resolve
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	for scanner.Scan() {
		line := scanner.Text()
		log.Printf("[%s] %s", tag, line)
		// Force flush by using os.Stderr/Stdout directly
	}
	if err := scanner.Err(); err != nil {
		log.Printf("[%s] Scanner error: %v", tag, err)
	}
}

// EnsureRunning starts Resolve if it's not already running
func (s *ResolveSupervisor) EnsureRunning(ctx context.Context) error {
	if s.isRunning() {
		return nil
	}
	// Single-instance guard
	if err := s.takeLock(); err != nil {
		return err
	}

	// Start Resolve -rr
	bin := "/Applications/DaVinci Resolve/DaVinci Resolve.app/Contents/MacOS/Resolve"
	s.cmd = exec.CommandContext(ctx, bin)

	// Pipe logs (optional)
	stdout, _ := s.cmd.StdoutPipe()
	stderr, _ := s.cmd.StderrPipe()

	if err := s.cmd.Start(); err != nil {
		s.releaseLock()
		return err
	}

	go streamAndTag(stdout, "RESOLVE-STDOUT")
	go streamAndTag(stderr, "RESOLVE-STDERR")

	return nil
}

// Stop gracefully stops the Resolve process
func (s *ResolveSupervisor) Stop() error {
	if s.cmd != nil && s.cmd.Process != nil {
		// Graceful termination
		if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
			log.Printf("Error sending SIGTERM to Resolve: %v", err)
			// Force kill if SIGTERM fails
			if err := s.cmd.Process.Kill(); err != nil {
				return fmt.Errorf("failed to kill Resolve process: %w", err)
			}
		}

		// Wait for process to exit
		if err := s.cmd.Wait(); err != nil {
			log.Printf("Resolve exited with error: %v", err)
		}

		s.cmd = nil
	}

	return s.releaseLock()
}

func main() {
	// Create output directory if it doesn't exist
	if err := os.MkdirAll(config.OutputPath, 0755); err != nil {
		log.Fatalf("Error creating output directory: %v", err)
	}
	/*
		// Start a background goroutine to periodically update disk status
		go func() {
			for {
				appState.mu.Lock()
				if !appState.ProcessingStatus.InProgress {
					updateDiskStatus()
				}
				appState.mu.Unlock()
				time.Sleep(5 * time.Second)
			}
		}()
	*/
	// Set up HTTP routes
	// Public routes (no auth required)
	http.HandleFunc("/login", loginHandler)
	http.HandleFunc("/logout", logoutHandler)

	// Protected routes (auth required)
	http.HandleFunc("/", requireAuth(indexHandler))
	http.HandleFunc("/api/disks", requireAuth(apiDisksHandler))
	http.HandleFunc("/api/tasks", requireAuth(apiTasksHandler))
	http.HandleFunc("/api/status", requireAuth(apiStatusHandler))
	http.HandleFunc("/api/matching-files", requireAuth(apiMatchingFilesHandler))
	http.HandleFunc("/api/start-processing", requireAuth(apiStartProcessingHandler))
	http.HandleFunc("/api/find-matches", requireAuth(apiFindMatchesHandler))

	// Serve static files
	fs := http.FileServer(http.Dir("static"))
	http.Handle("/static/", http.StripPrefix("/static/", fs))

	// Start the HTTP server
	serverAddr := fmt.Sprintf("%s:%d", config.Server.Host, config.Server.Port)
	log.Printf("Starting server at %s", serverAddr)
	log.Printf("Open http://%s in your browser", serverAddr)

	err := http.ListenAndServe(serverAddr, nil)
	if err != nil {
		log.Fatalf("Error starting server: %v", err)
	}
}
