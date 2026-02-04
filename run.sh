#!/bin/bash

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

# Build both binaries
echo "Building sreworker..."
go build -o sreworker ./cmd/server

echo "Building mcpserver..."
go build -o mcpserver ./cmd/mcpserver

# PID file for MCP server
MCP_PID=""

# Cleanup function
cleanup() {
    echo ""
    echo "Shutting down..."
    
    # Kill MCP server if running
    if [ -n "$MCP_PID" ] && kill -0 "$MCP_PID" 2>/dev/null; then
        echo "Stopping MCP server (PID: $MCP_PID)..."
        kill -TERM "$MCP_PID" 2>/dev/null || true
        wait "$MCP_PID" 2>/dev/null || true
    fi
    
    echo "Cleanup complete"
    exit 0
}

# Set up signal handlers
trap cleanup SIGINT SIGTERM SIGHUP

# Start MCP server in background
echo "Starting MCP server in background..."
./mcpserver &
MCP_PID=$!
echo "MCP server started (PID: $MCP_PID)"

# Give MCP server a moment to start
sleep 1

# Check if MCP server is still running
if ! kill -0 "$MCP_PID" 2>/dev/null; then
    echo "Error: MCP server failed to start"
    exit 1
fi

# Start sreworker in foreground
echo "Starting sreworker in foreground..."
echo "Press Ctrl+C to stop all services"
echo ""

# Run sreworker and capture its exit code
./sreworker
SREWORKER_EXIT=$?

# If sreworker exits, clean up MCP server
cleanup

exit $SREWORKER_EXIT
