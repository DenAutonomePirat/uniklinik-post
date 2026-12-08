document.addEventListener('DOMContentLoaded', () => {
    // Initialize the application
    initApp();
    
    // Set up polling for only processing status
    setInterval(updateProcessingStatus, 1000);
    
    // Set up event listeners
    document.getElementById('start-button').addEventListener('click', startProcessing);
    document.getElementById('scan-recordings-button').addEventListener('click', scanAndFindMatches);
});

// Global state
let disks = [];
let tasks = [];
let processingStatus = {
    inProgress: false,
    message: 'Klar',
    progress: 0,
    error: ''
};
let matchingFiles = {};
let selectedRecording = '';

// Initialize the application
async function initApp() {
    try {
        // Get initial data
        await Promise.all([
            updateTasksList(),
            updateProcessingStatus()
        ]);
        
        console.log('Application initialized');
    } catch (error) {
        console.error('Failed to initialize app:', error);
        showError('Kunne ikke oprette forbindelse til serveren. Kontrollér forbindelsen, og prøv igen.');
    }
}

// Scan attached SSD cards and find matching recordings in one step
async function scanAndFindMatches() {
    const scanButton = document.getElementById('scan-recordings-button');
    if (!scanButton || scanButton.disabled) return;

    scanButton.disabled = true;
    scanButton.textContent = 'Scanner SSD-kort...';
    disks = [];
    matchingFiles = {};
    selectedRecording = '';
    renderDisks();
    document.getElementById('matching-files-container').innerHTML =
        '<p class="loading">Venter på SSD-kort...</p>';
    updateRecordingSetupStatus('Scanner efter SSD-kort...');

    try {
        const response = await fetch('/api/disks');
        if (!response.ok) {
            throw new Error(`Server returned ${response.status}: ${response.statusText}`);
        }
        
        disks = await response.json();
        if (!Array.isArray(disks)) {
            throw new Error('Serveren returnerede en ugyldig liste over SSD-kort.');
        }
        renderDisks();

        document.getElementById('connection-status').className = 'connected';
        document.getElementById('connection-status').textContent = 'Forbundet';

        if (disks.length !== 2) {
            const message = disks.length === 0
                ? 'Der blev ikke fundet nogen SSD-kort. Tilslut begge kort, og scan igen.'
                : `Der blev fundet ${disks.length} SSD-kort. Tilslut præcis to kort, og scan igen.`;
            updateRecordingSetupStatus(message);
            document.getElementById('matching-files-container').innerHTML =
                `<p class="no-matches">${escapeHTML(message)}</p>`;
            showError(message);
            return;
        }

        disks.forEach(disk => {
            disk.selected = true;
        });
        renderDisks();
        updateRecordingSetupStatus('To SSD-kort fundet. Finder matchende optagelser...');
        document.getElementById('matching-files-container').innerHTML =
            '<p class="loading">Finder matchende optagelser...</p>';

        const matchingResponse = await fetch('/api/find-matches', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({
                selectedDisks: disks.map(disk => disk.identifier)
            })
        });
        if (!matchingResponse.ok) {
            const errorMessage = await matchingResponse.text();
            throw new Error(errorMessage || `Serverfejl (${matchingResponse.status}).`);
        }

        matchingFiles = await matchingResponse.json();
        renderMatchingFiles();
        const readyMatchCount = Object.values(matchingFiles).filter(recording => recording.ready).length;
        updateRecordingSetupStatus(readyMatchCount > 0
            ? `${readyMatchCount} matchende optagelsespar fundet. Vælg det ønskede par.`
            : 'Ingen match fundet. Kontrollér filerne på de valgte SSD-kort.');
    } catch (error) {
        console.error('Failed to scan disks and find matches:', error);
        showError(`Kunne ikke scanne SSD-kortene eller finde matchende optagelser: ${getLocalizedErrorMessage(error)}`);
        updateRecordingSetupStatus('Søgningen mislykkedes. Tryk på scan-knappen for at prøve igen.');
        document.getElementById('matching-files-container').innerHTML =
            '<p class="no-matches">Søgningen mislykkedes. Tryk på scan-knappen for at prøve igen.</p>';
    } finally {
        scanButton.disabled = false;
        scanButton.textContent = 'Scan SSD-kort og find optagelsespar';
    }
}

// Update tasks list
async function updateTasksList() {
    try {
        const response = await fetch('/api/tasks');
        if (!response.ok) {
            throw new Error(`Server returned ${response.status}: ${response.statusText}`);
        }
        
        tasks = await response.json();
        renderTasks();
    } catch (error) {
        console.error('Failed to update tasks list:', error);
    }
}

// Update processing status
async function updateProcessingStatus() {
    try {
        const response = await fetch('/api/status');
        if (!response.ok) {
            throw new Error(`Server returned ${response.status}: ${response.statusText}`);
        }
        
        processingStatus = await response.json();
        renderProcessingStatus();
        
        // Disable start button if processing is in progress
        document.getElementById('start-button').disabled = processingStatus.inProgress;
    } catch (error) {
        console.error('Failed to update processing status:', error);
    }
}

// Render disks
function renderDisks() {
    const container = document.getElementById('disks-container');
    
    if (disks.length === 0) {
        container.innerHTML = '<p class="no-matches">SSD-kortene vises her efter scanning.</p>';
        return;
    }
    
    let html = '';
    
    disks.forEach(disk => {
        // Ensure brawFiles is not null or undefined
        const brawFiles = disk.brawFiles || [];
        
        html += `
            <div class="disk-card ${disk.selected ? 'selected' : ''}" data-id="${disk.identifier}">
                <div class="disk-header">
                    <div class="disk-name">${disk.name || 'Ukendt disk'}</div>
                </div>
                <div class="disk-info">
                    <p><strong>Identifikation:</strong> ${disk.identifier}</p>
                    <p><strong>Størrelse:</strong> ${disk.size}</p>
                    <p><strong>Placering:</strong> ${disk.mountPoint}</p>
                    <p><strong>BRAW-filer:</strong> ${brawFiles.length}</p>
                </div>
                ${brawFiles.length > 0 ? `
                    <div class="disk-files">
                        <ul>
                            ${brawFiles.map(file => `<li>${file.split('/').pop()}</li>`).join('')}
                        </ul>
                    </div>
                ` : ''}
            </div>
        `;
    });
    
    container.innerHTML = html;
}

// Render tasks
function renderTasks() {
    const container = document.getElementById('tasks-container');
    
    if (tasks.length === 0) {
        container.innerHTML = '<p class="loading">Ingen opgaver er tilgængelige.</p>';
        return;
    }
    
    let html = '';
    
    tasks.forEach(task => {
        html += `
            <div class="task-item ${task.selected ? 'selected' : ''}" data-id="${task.id}">
                <input type="checkbox" class="task-checkbox" ${task.selected ? 'checked' : ''}>
                <div class="task-info">
                    <div class="task-name">${task.name}</div>
                    <div class="task-description">${task.description}</div>
                </div>
            </div>
        `;
    });
    
    container.innerHTML = html;
    
    // Add event listeners to task items
    document.querySelectorAll('.task-item').forEach(item => {
        item.addEventListener('click', function(e) {
            // Don't toggle if clicking on the checkbox directly
            if (e.target.classList.contains('task-checkbox')) return;
            
            const checkbox = this.querySelector('.task-checkbox');
            checkbox.checked = !checkbox.checked;
            
            // Toggle selected class
            this.classList.toggle('selected', checkbox.checked);
        });
        
        // Add event listener to checkbox
        const checkbox = item.querySelector('.task-checkbox');
        checkbox.addEventListener('change', function() {
            item.classList.toggle('selected', this.checked);
        });
    });
}

// Render processing status
function renderProcessingStatus() {
    const container = document.getElementById('status-container');
    const statusMessage = container.querySelector('.status-message');
    const progressBar = document.getElementById('progress-bar');
    const errorMessage = document.getElementById('error-message');
    
    statusMessage.textContent = processingStatus.message;
    progressBar.style.width = `${processingStatus.progress}%`;
    progressBar.textContent = `${processingStatus.progress}%`;
    
    if (processingStatus.error) {
        errorMessage.textContent = `Fejl: ${processingStatus.error}`;
        errorMessage.style.display = 'block';
    } else {
        errorMessage.style.display = 'none';
    }
}

// Render matching files
function renderMatchingFiles() {
    const container = document.getElementById('matching-files-container');
    const recordings = Object.entries(matchingFiles).sort(([first], [second]) => first.localeCompare(second));
    
    if (recordings.length === 0) {
        const message = disks.length === 2
            ? 'Der blev ikke fundet matchende optagelser på de valgte SSD-kort.'
            : 'Scan kortene for at vise matchende optagelser.';
        container.innerHTML = `<p class="no-matches">${message}</p>`;
        return;
    }

    if (!recordings.some(([recordingID, recording]) => recordingID === selectedRecording && recording.ready)) {
        selectedRecording = '';
    }
    
    let html = '';
    
    for (const [recordingID, recording] of recordings) {
        const checked = recordingID === selectedRecording ? 'checked' : '';
        const disabled = recording.ready ? '' : 'disabled';
        html += `
            <div class="matching-group">
                <label class="matching-group-title">
                    <input type="radio" name="recording-select" data-recording-id="${escapeHTML(recordingID)}" ${checked} ${disabled}>
                    Optagelse: ${escapeHTML(recordingID)}
                </label>
                ${recording.ready ? '' : `<p class="no-matches">${escapeHTML(recording.message)}</p>`}
                <ul class="matching-files-list">
                    ${recording.files.map(file => `<li>${escapeHTML(file.split('/').pop())}</li>`).join('')}
                </ul>
            </div>
        `;
    }
    
    container.innerHTML = html;
    container.querySelectorAll('input[name="recording-select"]').forEach(radio => {
        radio.addEventListener('change', function() {
            selectedRecording = this.dataset.recordingId;
        });
    });
}

function getSelectedDiskIDs() {
    return disks.filter(disk => disk.selected).map(disk => disk.identifier);
}

function updateRecordingSetupStatus(message) {
    const status = document.getElementById('recording-setup-status');
    if (!status) return;

    if (message) {
        status.textContent = message;
        return;
    }

    status.textContent = disks.length === 2
        ? 'To SSD-kort fundet.'
        : 'Indsæt begge SSD-kort, og scan for at vise optagelserne.';
}

// Start processing
async function startProcessing() {
    // Get selected disks
    const selectedDisks = getSelectedDiskIDs();
    
    // Get selected tasks
    const selectedTasks = Array.from(document.querySelectorAll('.task-checkbox:checked'))
        .map(checkbox => checkbox.closest('.task-item').dataset.id);
    const selectedRecordingInput = document.querySelector('input[name="recording-select"]:checked');
    const selectedRecordingId = selectedRecordingInput ? selectedRecordingInput.dataset.recordingId : '';
    const archiveTaskSelected = selectedTasks.some(task => task === 'import' || task === 'importToAi');
    
    // Processing always requires a pair of SSD cards and at least one task.
    if (selectedDisks.length !== 2) {
        showError('Vælg præcis to SSD-kort for at starte behandlingen.');
        return;
    }
    
    if (selectedTasks.length === 0) {
        showError('Vælg mindst én opgave.');
        return;
    }

    if (archiveTaskSelected && !selectedRecordingId) {
        showError('Vælg et komplet optagelsespar til arkivering.');
        return;
    }
    
    try {
        const response = await fetch('/api/start-processing', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({
                selectedDisks,
                selectedTasks,
                selectedRecording: selectedRecordingId
            })
        });
        
        if (!response.ok) {
            const errorMessage = await response.text();
            throw new Error(errorMessage || `Serverfejl (${response.status}).`);
        }
        
        // Update status immediately
        updateProcessingStatus();
    } catch (error) {
        console.error('Failed to start processing:', error);
        showError(`Kunne ikke starte behandlingen: ${getLocalizedErrorMessage(error)}`);
    }
}

function escapeHTML(value) {
    return String(value).replace(/[&<>"']/g, character => ({
        '&': '&amp;',
        '<': '&lt;',
        '>': '&gt;',
        '"': '&quot;',
        "'": '&#39;'
    })[character]);
}

function getLocalizedErrorMessage(error) {
    if (error instanceof TypeError) {
        return 'Kontrollér forbindelsen, og prøv igen.';
    }

    return error.message;
}

// Show error message
function showError(message) {
    const errorMessage = document.getElementById('error-message');
    errorMessage.textContent = message;
    errorMessage.style.display = 'block';
    
    // Hide after 5 seconds
    setTimeout(() => {
        errorMessage.style.display = 'none';
    }, 5000);
}
