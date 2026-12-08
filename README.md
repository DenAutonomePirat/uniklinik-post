# Camera SSD Post-Processing Tool

A web-based tool for processing recordings from dual camera setups. This application provides a user interface for detecting SSDs inserted into a Mac Studio, finding matching recordings, processing them with DaVinci Resolve, and optionally performing a secure erase.

## Features

- Web-based user interface for real-time feedback
- Automatic detection of SSD drives
- Identification of matching recordings across multiple SSDs
- Integration with DaVinci Resolve for post-processing
- Creation of multicam clips and timelines
- Optional secure erase of SSDs after processing
- Task selection for customizable workflow

## Requirements

- macOS (tested on Mac Studio)
- Go 1.16 or higher
- Python 3.6 or higher
- DaVinci Resolve Studio (with scripting support)
  disable automatic updates
- Blackmagic camera SSDs with BRAW recordings
- Web browser

## Installation

1. Clone this repository
2. Configure your settings in `config.yaml`
3. Run the application:



```bash
go build uniklinik_post.go
./uniklinik_post
```

4. Open your web browser and navigate to `http://localhost:8080`


5. To set up the application to run at startup, customize `start_with_nas.sh` with the Synology server, share, and SMB username. Configure non-interactive SMB credentials for `uniklinik_system` in `/Users/uniklinik_system/Library/Preferences/nsmb.conf` (keep the credentials file private), then install the script and `uniklinik_post.plist` under the paths specified in the plist.
6. Set `output_path` and `ai_output_path` in `config.yaml` to directories under the mount point in `start_with_nas.sh`. The script retries the SMB mount for up to two minutes and does not start the app unless it sees that share mounted at the configured path.


## Configuration

Edit the `config.yaml` file to configure your settings:

```yaml
# Path to save processed projects
output_path: "/m/n/t"

# Separate path for original files in the AI archive.
# If left empty, files are copied to an AI subfolder inside output_path.
ai_output_path: ""

# Names of known drives to look for (optional)
known_drive_names:
  - "CAM1_SSD"
  - "CAM2_SSD"
  - "BLACKMAGIC"

# Whether to offer secure erase after processing
secure_erase: true

# Server configuration for web interface
server:
  host: "localhost"
  port: 8080
```

## Usage

1. Start the application and open the web interface in your browser
2. Insert SSDs containing recordings from your cameras
3. The application will automatically detect the SSDs and display them in the interface
4. Insert exactly two SSDs and click "Scan SSD-kort og find optagelsespar". The application scans both cards and displays matching filename pairs.
5. Review the matching filename-based pairs and choose the intended pair before archiving.
6. Select the processing tasks. The student archive runs the DaVinci Resolve script; the AI archive copies the original BRAW files to `ai_output_path` (or an `AI` subfolder inside `output_path` when left empty). Existing exports are kept; a new `v2`, `v3`, etc. folder is used when a filename already exists.
7. Formatting and secure erase are blocked while unarchived BRAW files remain on the selected SSDs.
8. Click "Start Processing" to begin.
9. Monitor the progress in the web interface.

## Workflow

1. Record footage on two Blackmagic cameras
2. Insert both SSDs into the Mac Studio
3. Insert both SSDs and use the single scan button in the web interface
4. The application automatically finds matching recordings; select the intended pair and tasks
5. The Python script imports the recordings into DaVinci Resolve
6. The processed project is saved to the configured output path
7. Optionally, the SSDs can be securely erased

## Project Structure

- `main.go`: Main Go application with web server and SSD detection
- `post.py`: Python script for DaVinci Resolve integration
- `config.yaml`: Configuration file
- `templates/`: HTML templates for the web interface
- `static/`: Static assets (CSS, JavaScript) for the web interface

## License

This project is licensed under the MIT License - see the LICENSE file for details.

## Acknowledgments

- Based on the Blackmagic Camera Control REST API
- Uses DaVinci Resolve's Python scripting API
