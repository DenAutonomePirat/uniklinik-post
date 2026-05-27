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


5. To set up the application to run at startup, follow the instructions for launchd on macOS:


## Configuration

Edit the `config.yaml` file to configure your settings:

```yaml
# Path to save processed projects
output_path: "/m/n/t"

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
4. Select the SSDs you want to process
5. Choose the tasks you want to perform (Import to DaVinci Resolve, Secure Erase)
6. Click "Start Processing" to begin
7. Monitor the progress in the web interface

## Workflow

1. Record footage on two Blackmagic cameras
2. Insert both SSDs into the Mac Studio
3. Use the web interface to select the SSDs and tasks
4. The application finds matching recordings and processes them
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
