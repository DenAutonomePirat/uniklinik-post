# CAS Authentication Setup

This application now supports CAS (Central Authentication Service) authentication, specifically configured for AAU (Aalborg University) CAS server.

## Configuration

The CAS authentication is configured in `config.yaml`. Here's what each setting means:

```yaml
cas:
  # Set to true to enable CAS authentication
  enabled: true
  
  # AAU CAS server URL
  server_url: "https://signon.aau.dk/cas"
  
  # Your application's service URL (used in CAS callbacks)
  # This must be the actual URL where your application is accessible
  service_url: "http://localhost:8080"
  
  # Session secret key for encrypting session cookies
  # IMPORTANT: Change this to a secure random string in production!
  session_secret: "change-me-to-a-secure-random-string-in-production"
```

## How It Works

1. **Unauthenticated User**: When an unauthenticated user accesses any protected route, they are redirected to `/login`

2. **Login Flow**: 
   - The `/login` handler redirects the user to the CAS server at `https://signon.aau.dk/cas/login`
   - User logs in with their AAU credentials
   - CAS redirects back to your application with a ticket parameter: `?ticket=ST-...`

3. **Ticket Validation**: 
   - The application validates the ticket by contacting the CAS server
   - CAS confirms the user's identity
   - A session cookie is created to maintain the authenticated state

4. **Session Management**: 
   - User credentials are stored in encrypted session cookies
   - The session remains valid until logout or cookie expiration

5. **Logout**: 
   - Users can access `/logout` to clear their session
   - They are redirected to the CAS logout page

## Enabling/Disabling CAS

### To Enable CAS:
```yaml
cas:
  enabled: true
  server_url: "https://signon.aau.dk/cas"
  service_url: "https://your-app-url:8080"  # Update this to your actual URL
  session_secret: "your-secure-secret-key"
```

### To Disable CAS (for local testing):
```yaml
cas:
  enabled: false
```

When CAS is disabled, the application runs without authentication and uses a default local user.

## Important Security Notes

1. **Session Secret**: 
   - Change `session_secret` to a secure random string in production
   - Keep this secret safe and never commit it to version control
   - Example: Use `openssl rand -base64 32` to generate a secure key

2. **Service URL**: 
   - Must match the URL where your application is actually accessible
   - Users will be redirected to this URL after CAS login
   - For example: `https://myapp.aau.dk:8080`

3. **HTTPS**: 
   - CAS works with both HTTP and HTTPS
   - For production, strongly recommend using HTTPS with valid SSL certificates

## Public vs Protected Routes

### Public Routes (No Authentication Required):
- `/login` - Initiates CAS login
- `/logout` - Clears session and logs out
- `/static/*` - Static assets (CSS, JS, etc.)

### Protected Routes (Authentication Required When CAS Enabled):
- `/` - Main interface
- `/api/disks` - Get disk status
- `/api/tasks` - Get available tasks
- `/api/status` - Get processing status
- `/api/matching-files` - Get matching files
- `/api/start-processing` - Start processing tasks
- `/api/find-matches` - Find matching files

## Troubleshooting

### Users redirected to login loop:
- Check that `service_url` in config.yaml matches your actual application URL
- Verify the CAS server is reachable from your application

### Sessions not persisting:
- Ensure `session_secret` is set correctly in config.yaml
- Check that cookies are enabled in the browser

### CAS server connection errors:
- Verify `server_url` is correct: `https://signon.aau.dk/cas`
- Check network connectivity to the CAS server
- Review application logs for detailed error messages

## Building and Running

```bash
# Build the application
go build -o main

# Run with CAS enabled (using config.yaml settings)
./main

# Or run with specific settings by modifying config.yaml before building
```

## Testing

### With CAS Enabled:
1. Navigate to `http://localhost:8080`
2. You'll be redirected to AAU CAS login
3. Enter your AAU credentials
4. You'll be redirected back to the application

### With CAS Disabled:
1. Navigate to `http://localhost:8080`
2. You'll have direct access to the application
3. All features work normally without authentication

## Dependencies

The CAS authentication implementation uses:
- `github.com/gorilla/sessions` - Session management
- Standard Go `net/http` - For HTTP communication with CAS server
- Go's `crypto` packages - For session encryption

## Next Steps

1. Update `service_url` in `config.yaml` to your actual application URL
2. Generate and set a secure `session_secret` 
3. Test with a real AAU account
4. Monitor logs to ensure smooth authentication flow
