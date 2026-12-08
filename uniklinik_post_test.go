package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateSelectedDiskIDsRequiresTwoKnownDisks(t *testing.T) {
	disks := []DiskStatus{
		{Identifier: "disk1"},
		{Identifier: "disk2"},
		{Identifier: "disk3"},
	}

	tests := []struct {
		name        string
		selectedIDs []string
		wantErr     bool
	}{
		{name: "two known disks", selectedIDs: []string{"disk1", "disk2"}},
		{name: "no disks", wantErr: true},
		{name: "one disk", selectedIDs: []string{"disk1"}, wantErr: true},
		{name: "three disks", selectedIDs: []string{"disk1", "disk2", "disk3"}, wantErr: true},
		{name: "duplicate disk", selectedIDs: []string{"disk1", "disk1"}, wantErr: true},
		{name: "unknown disk", selectedIDs: []string{"disk1", "missing"}, wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			selected, err := validateSelectedDiskIDs(test.selectedIDs, disks)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateSelectedDiskIDs error = %v, wantErr %v", err, test.wantErr)
			}
			if err == nil && len(selected) != 2 {
				t.Errorf("selected %d disks, want 2", len(selected))
			}
		})
	}
}

func TestCopyMatchedFilesToAI_UsesFilenameDerivedDirectory(t *testing.T) {
	sourceRoot := t.TempDir()
	outputPath := filepath.Join(t.TempDir(), "AI")
	filenames := []string{
		"0001_2222_01_CAM1.braw",
		"0001_2222_01_CAM2.braw",
	}
	sources := []string{
		filepath.Join(sourceRoot, "CAM1_SSD", filenames[0]),
		filepath.Join(sourceRoot, "CAM2_SSD", filenames[1]),
	}
	contents := []string{"camera one", "camera two"}

	for i, source := range sources {
		if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(source, []byte(contents[i]), 0644); err != nil {
			t.Fatal(err)
		}
	}

	if err := copyMatchedFilesToAI(sources, outputPath); err != nil {
		t.Fatalf("copyMatchedFilesToAI returned an error: %v", err)
	}

	for i, filename := range filenames {
		destination := filepath.Join(outputPath, "0001", "2222", filename)
		got, err := os.ReadFile(destination)
		if err != nil {
			t.Fatalf("read copied file %q: %v", destination, err)
		}
		if string(got) != contents[i] {
			t.Errorf("copied file %q = %q, want %q", destination, got, contents[i])
		}
	}
}

func TestCopyMatchedFilesToAI_CreatesNewVersionOnConflict(t *testing.T) {
	sourceRoot := t.TempDir()
	outputPath := filepath.Join(t.TempDir(), "AI")
	filenames := []string{"0001_2222_01_CAM1.braw", "0001_2222_01_CAM2.braw"}
	sourcePaths := []string{
		filepath.Join(sourceRoot, "CAM1_SSD", filenames[0]),
		filepath.Join(sourceRoot, "CAM2_SSD", filenames[1]),
	}
	for _, source := range sourcePaths {
		if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(source, []byte("source"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	existingFile := filepath.Join(outputPath, "0001", "2222", filenames[1])
	if err := os.MkdirAll(filepath.Dir(existingFile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existingFile, []byte("keep me"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := copyMatchedFilesToAI(sourcePaths, outputPath); err != nil {
		t.Fatalf("copyMatchedFilesToAI returned an error: %v", err)
	}

	got, err := os.ReadFile(existingFile)
	if err != nil {
		t.Fatalf("read existing file: %v", err)
	}
	if string(got) != "keep me" {
		t.Errorf("existing file was modified: got %q", got)
	}
	for _, filename := range filenames {
		versionedFile := filepath.Join(outputPath, "0001", "2222", "v2", filename)
		if _, err := os.Stat(versionedFile); err != nil {
			t.Errorf("expected versioned copy %q: %v", versionedFile, err)
		}
	}
}

func TestCopyMatchedFilesToAI_RejectsOutputPathInsideSourceDrive(t *testing.T) {
	sourceRoot := t.TempDir()
	filenames := []string{"0001_2222_01_CAM1.braw", "0001_2222_01_CAM2.braw"}
	sourcePaths := []string{
		filepath.Join(sourceRoot, "CAM1_SSD", filenames[0]),
		filepath.Join(sourceRoot, "CAM2_SSD", filenames[1]),
	}
	for _, source := range sourcePaths {
		if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(source, []byte("source"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	outputPath := filepath.Join(sourceRoot, "CAM1_SSD", "AI")
	err := copyMatchedFilesToAI(sourcePaths, outputPath)
	if err == nil {
		t.Fatal("expected an error when the output path is inside a source drive")
	}
	if _, err := os.Stat(outputPath); !os.IsNotExist(err) {
		t.Errorf("output directory should not be created on a source drive; stat error = %v", err)
	}
}

func TestFindMatchingRecordingsGroupsAllPairsByFilename(t *testing.T) {
	sourceRoot := t.TempDir()
	camera1 := filepath.Join(sourceRoot, "CAM1_SSD")
	camera2 := filepath.Join(sourceRoot, "CAM2_SSD")
	files := map[string][]string{
		camera1: {
			"0001_2222_01_20260513_TERAPI1_CAM1.braw",
			"0001_2222_02_20260513_TERAPI1_CAM1.braw",
			"0001_2222_03_20260513_TERAPI1_CAM1.braw",
		},
		camera2: {
			"0001_2222_01_20260513_TERAPI1_CAM2.braw",
			"0001_2222_02_20260513_TERAPI1_CAM2.braw",
		},
	}

	for directory, filenames := range files {
		if err := os.MkdirAll(directory, 0755); err != nil {
			t.Fatal(err)
		}
		for _, filename := range filenames {
			if err := os.WriteFile(filepath.Join(directory, filename), []byte(filename), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}

	matches, err := findMatchingRecordings([]Partition{
		{Identifier: "disk1", MountPoint: camera1},
		{Identifier: "disk2", MountPoint: camera2},
	})
	if err != nil {
		t.Fatalf("findMatchingRecordings returned an error: %v", err)
	}
	if len(matches) != 3 {
		t.Fatalf("found %d recording groups, want 3", len(matches))
	}
	if !matches["0001_2222_01_20260513_TERAPI1"].Ready {
		t.Error("first camera pair should be ready")
	}
	if !matches["0001_2222_02_20260513_TERAPI1"].Ready {
		t.Error("second camera pair should be ready")
	}
	if matches["0001_2222_03_20260513_TERAPI1"].Ready {
		t.Error("incomplete pair should not be ready")
	}
}
