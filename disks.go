package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
)

// Disk represents a physical disk containing partitions.
type Disk struct {
	DeviceID   string
	IsSSD      bool
	Partitions []Partition
}

// Partition describes a disk partition and its metadata.
type Partition struct {
	Number     string
	Type       string
	Name       string
	Size       string
	Identifier string
	MountPoint string
}

// GetBrawFiles returns all .braw files on a mounted partition.
func (p *Partition) GetBrawFiles() ([]string, error) {
	var brawFiles []string
	if p.MountPoint != "" {
		dirls, err := os.ReadDir(p.MountPoint)
		if err != nil {
			return nil, err
		}
		for _, d := range dirls {
			if !d.IsDir() && strings.HasSuffix(d.Name(), ".braw") && !strings.HasPrefix(d.Name(), "._") {
				brawFiles = append(brawFiles, fmt.Sprintf("%+v/%s", p.MountPoint, d.Name()))
			}
		}
	}
	return brawFiles, nil
}

// Unmount detaches the partition using diskutil.
func (p *Partition) Unmount() error {
	cmd := exec.Command("diskutil", "unmount", p.Identifier)
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("error unmounting partition %s: %v", p.Identifier, err)
	}
	return nil
}

// getAttachedSSD enumerates external physical disks and returns their partitions.
func getAttachedSSD() ([]Partition, error) {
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
	for _, diskID := range externalDisks {
		infoCmd := exec.Command("diskutil", "info", diskID)
		infoOutput, err := infoCmd.Output()
		if err != nil {
			return nil, fmt.Errorf("error getting info for disk %s: %v", diskID, err)
		}

		info := string(infoOutput)
		if isSSD(info) {
			disk := Disk{DeviceID: diskID, IsSSD: true}

			partCmd := exec.Command("diskutil", "list", "/dev/"+diskID)
			partOutput, err := partCmd.Output()
			if err != nil {
				return nil, fmt.Errorf("error getting partitions for disk %s: %v", diskID, err)
			}

			disk.Partitions = parsePartitions(string(partOutput))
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

// parsePartitions reads the output of `diskutil list` and returns partitions.
func parsePartitions(output string) []Partition {
	var partitions []Partition
	var inPartitionSection bool

	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.Contains(line, "#:") && strings.Contains(line, "TYPE") {
			inPartitionSection = true
			continue
		}
		if inPartitionSection {
			fields := strings.Fields(line)
			if len(fields) >= 5 {
				partNum := strings.TrimSuffix(fields[0], ":")
				partType := fields[1]
				var partName, partSize, partIdentifier string
				partIdentifier = fields[len(fields)-1]
				partSize = fields[len(fields)-2]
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

// isSSD examines diskutil info output to decide if disk is SSD.
func isSSD(info string) bool {
	lower := strings.ToLower(info)
	return strings.Contains(lower, "solid state") ||
		strings.Contains(lower, "ssd") ||
		(strings.Contains(lower, "medium type:") && !strings.Contains(lower, "medium type: rotational"))
}

// extractValue reads a key from diskutil info output.
func extractValue(info, key string) string {
	scanner := bufio.NewScanner(strings.NewReader(info))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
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

// updateDiskStatus refreshes the appState.Disks slice.
func updateDiskStatus() {
	partitions, err := getAttachedSSD()
	if err != nil {
		log.Printf("Error getting attached SSDs: %v", err)
		return
	}

	var mountedPartitions []Partition
	for _, p := range partitions {
		if p.MountPoint != "" {
			mountedPartitions = append(mountedPartitions, p)
		}
	}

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

	updateMatchingFiles()
}

// updateMatchingFiles computes matching recordings for selected disks.
func updateMatchingFiles() {
	var selectedPartitions []Partition
	for _, disk := range appState.Disks {
		if disk.Selected {
			for _, p := range getPartitionByIdentifier(disk.Identifier) {
				selectedPartitions = append(selectedPartitions, p)
			}
		}
	}

	matches, err := findMatchingRecordings(selectedPartitions)
	if err != nil {
		log.Printf("Error finding matching recordings: %v", err)
		return
	}

	appState.MatchingFiles = matches
}

// getPartitionByIdentifier returns partitions with matching identifier.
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

// findMatchingRecordings identifies the largest .braw files across partitions.
func findMatchingRecordings(partitions []Partition) (map[string][]string, error) {
	matches := make(map[string][]string)
	fmt.Printf("Finding largest BRAW files for partitions: %+v\n", partitions)

	var largestFiles []string
	for _, p := range partitions {
		brawFiles, err := p.GetBrawFiles()
		if err != nil {
			log.Printf("Error getting BRAW files for partition %s: %v", p.Identifier, err)
			continue
		}
		if len(brawFiles) == 0 {
			continue
		}
		var largestFile string
		var largestSize int64 = 0
		for _, brawFile := range brawFiles {
			fileInfo, err := os.Stat(brawFile)
			if err != nil {
				log.Printf("Error getting file info for %s: %v", brawFile, err)
				continue
			}
			if fileInfo.Size() > largestSize {
				largestSize = fileInfo.Size()
				largestFile = brawFile
			}
		}
		if largestFile != "" {
			fmt.Printf("Largest BRAW file in partition %s: %s (size: %d bytes)\n",
				p.Identifier, largestFile, largestSize)
			largestFiles = append(largestFiles, largestFile)
		}
	}
	if len(largestFiles) >= 2 {
		matches["LARGEST_FILES"] = largestFiles
	}
	fmt.Printf("Found matches: %+v\n", matches)
	return matches, nil
}

// processSelectedDisks executes the selected tasks against the chosen partitions.
func processSelectedDisks() {
	appState.mu.Lock()
	appState.ProcessingStatus.Message = "Finding matching recordings..."
	appState.ProcessingStatus.Progress = 10
	appState.mu.Unlock()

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

	matches, err := findMatchingRecordings(selectedPartitions)
	if err != nil {
		appState.mu.Lock()
		appState.ProcessingStatus.InProgress = false
		appState.ProcessingStatus.Message = "Error finding matching recordings"
		appState.ProcessingStatus.Error = err.Error()
		appState.mu.Unlock()
		return
	}

	appState.mu.Lock()
	appState.MatchingFiles = matches
	appState.ProcessingStatus.Message = "Found matching recordings"
	appState.ProcessingStatus.Progress = 20
	appState.mu.Unlock()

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

	noMatches := len(matches) == 0
	if noMatches {
		appState.mu.Lock()
		appState.ProcessingStatus.Message = "No matching recordings found. Skipping import tasks."
		appState.ProcessingStatus.Progress = 30
		appState.mu.Unlock()
		importSelected = false
		importToAiSelected = false
	}

	if importSelected || importToAiSelected {
		appState.mu.Lock()
		appState.ProcessingStatus.Message = "Importing to DaVinci Resolve..."
		appState.ProcessingStatus.Progress = 40
		appState.mu.Unlock()

		err := runPostProcessScript(matches, config.OutputPath)
		if err != nil {
			appState.mu.Lock()
			appState.ProcessingStatus.Message = "Error importing to DaVinci Resolve"
			appState.ProcessingStatus.Error = err.Error()
			appState.ProcessingStatus.Progress = 50
			appState.mu.Unlock()
		} else {
			appState.mu.Lock()
			appState.ProcessingStatus.Message = "Import to DaVinci Resolve completed"
			appState.ProcessingStatus.Progress = 60
			appState.mu.Unlock()
		}
	} else if noMatches {
		appState.mu.Lock()
		appState.ProcessingStatus.Progress = 60
		appState.mu.Unlock()
	}

	if quickFormatSelected {
		appState.mu.Lock()
		appState.ProcessingStatus.Message = "Performing quick format..."
		appState.ProcessingStatus.Progress = 70
		appState.mu.Unlock()

		for _, p := range selectedPartitions {
			appState.mu.Lock()
			appState.ProcessingStatus.Message = fmt.Sprintf("Quick formatting partition %s...", p.Name)
			appState.mu.Unlock()

			if err := p.Unmount(); err != nil {
				appState.mu.Lock()
				appState.ProcessingStatus.Message = fmt.Sprintf("Error unmounting partition %s", p.Name)
				appState.ProcessingStatus.Error = err.Error()
				appState.mu.Unlock()
				continue
			}

			cmd := exec.Command("diskutil", "eraseVolume", "HFS+", p.Name, p.Identifier)
			err := cmd.Run()
			if err != nil {
				appState.mu.Lock()
				appState.ProcessingStatus.Message = fmt.Sprintf("Error formatting partition %s", p.Name)
				appState.ProcessingStatus.Error = err.Error()
				appState.mu.Unlock()
			}
		}
	}

	if eraseSelected {
		appState.mu.Lock()
		appState.ProcessingStatus.Message = "Performing secure erase..."
		appState.ProcessingStatus.Progress = 80
		appState.mu.Unlock()

		for _, p := range selectedPartitions {
			appState.mu.Lock()
			appState.ProcessingStatus.Message = fmt.Sprintf("Erasing partition %s...", p.Name)
			appState.mu.Unlock()

			err := secureErasePartition(p)
			if err != nil {
				appState.mu.Lock()
				appState.ProcessingStatus.Message = fmt.Sprintf("Error erasing partition %s", p.Name)
				appState.ProcessingStatus.Error = err.Error()
				appState.mu.Unlock()
			}
		}
	}

	if ejectSelected {
		appState.mu.Lock()
		appState.ProcessingStatus.Message = "Ejecting drives..."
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

	appState.mu.Lock()
	appState.ProcessingStatus.InProgress = false
	appState.ProcessingStatus.Message = "Processing completed"
	appState.ProcessingStatus.Progress = 100
	appState.mu.Unlock()
}
