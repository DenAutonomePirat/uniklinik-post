# Camera SSD Post-Processing Tool

A web tool for processing recordings from dual camera setups, detecting SSDs, finding matching recordings, and processing with DaVinci Resolve.

## Features

- Web interface with real-time feedback
- Auto-detection of SSD drives
- Matching recordings across multiple SSDs
- DaVinci Resolve integration
- Export options for media files
- Optional formatting/secure erase
- Institutional authentication support

## Authentication

The application supports institutional single sign-on:

- Landing page for unauthenticated users
- Authentication through configurable CAS server
- Session management via encrypted cookies
- Protected API endpoints with public static assets

## Requirements

- macOS
- Go 1.16+
- Python 3.6+
- DaVinci Resolve Studio
- Blackmagic camera SSDs
- Web browser

## Installation

1. Clone repository
2. Configure `config.yaml`
3. Run with `go run main.go`
4. Access via `http://localhost:8080`

## TODO: Secure Deployment

For isolated LAN environments:

- [ ] Self-signed TLS certificates
- [ ] Local hostfile configuration
- [ ] HTTPS service configuration
- [ ] Security hardening

## Configuration

```yaml
# Output location
output_path: "/path/to/output/directory/"

# Known drive names
known_drive_names:
  - "CAM1_SSD"
  - "CAM2_SSD"
  - "BLACKMAGIC"

secure_erase: true

server:
  host: "localhost"
  port: 8080

# Authentication settings
cas:
  enabled: true
  server_url: "https://signon.example.org/cas"
  service_url: "http://localhost:8080"  # If CAS is enabled, url must be resolvable by client, and tls must be developed (cross-origin issues with localhost and http)
  session_secret: ""  # Auto-generated if empty
```

## Processing Tasks

1. **Export Standard Version**: Split-screen export (30 min)
2. **Export Analysis Version**: For specialized processing (30 min)
3. **Quick Format**: For SSDs in rotation (5 min)
4. **Secure Erase**: Complete data removal (60 min)
5. **Eject Drives**: Safe removal after processing

## Workflow

1. **Login** with institutional credentials
2. **Select SSDs** with camera recordings
3. **Choose tasks** to perform
4. **Start processing** and monitor progress
5. **Retrieve** processed files when complete

## Project Structure

- `main.go`: Application entry point
- `auth.go`: Authentication implementation
- `config.go`: Configuration management
- `disks.go`: SSD detection
- `handlers.go`: HTTP request handlers
- `resolve.go`: DaVinci Resolve integration
- `state.go`: Application state management
- `post.py`: Resolve automation script
- `templates/`, `static/`, `resolve/assets/`: Resources
