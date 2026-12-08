#!/bin/bash

# Run script for Camera SSD Post-Processing Tool

# Make sure DaVinci Resolve is running
echo "Checking if DaVinci Resolve is running..."
if ! pgrep -x "DaVinci Resolve" > /dev/null; then
    echo "DaVinci Resolve is not running. Starting it now..."
    open -a "DaVinci Resolve"
    
    # Wait for DaVinci Resolve to start
    echo "Waiting for DaVinci Resolve to start..."
    sleep 10
fi

# Run the Go application
echo "Starting SSD post-processing application..."
go run main.go