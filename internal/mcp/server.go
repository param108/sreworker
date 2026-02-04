package mcp

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// JSON-RPC structures
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      interface{} `json:"id,omitempty"`
	Result  interface{} `json:"result,omitempty"`
	Error   *RPCError   `json:"error,omitempty"`
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// MCP Protocol structures
type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type Capabilities struct {
	Tools *ToolsCapability `json:"tools,omitempty"`
}

type ToolsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

type InitializeResult struct {
	ProtocolVersion string       `json:"protocolVersion"`
	ServerInfo      ServerInfo   `json:"serverInfo"`
	Capabilities    Capabilities `json:"capabilities"`
}

type Tool struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	InputSchema InputSchema `json:"inputSchema"`
}

type InputSchema struct {
	Type       string              `json:"type"`
	Properties map[string]Property `json:"properties"`
	Required   []string            `json:"required,omitempty"`
}

type Property struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

type ToolsListResult struct {
	Tools []Tool `json:"tools"`
}

type ToolCallParams struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments"`
}

type ToolResult struct {
	Content []ContentBlock `json:"content"`
	IsError bool           `json:"isError,omitempty"`
}

type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// Server is the MCP server for VictoriaMetrics tools
type Server struct {
	vmURL      string // VictoriaMetrics URL for counters/metrics
	vlURL      string // VictoriaLogs URL for logs
	httpClient *http.Client
}

// NewServer creates a new MCP server
func NewServer(vmURL, vlURL string) *Server {
	return &Server{
		vmURL: vmURL,
		vlURL: vlURL,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// Run starts the MCP server on HTTP
func (s *Server) Run(listenAddr string) error {
	http.HandleFunc("/mcp", s.handleHTTP)
	log.Printf("MCP server listening on %s/mcp", listenAddr)
	return http.ListenAndServe(listenAddr, nil)
}

// handleHTTP handles incoming HTTP requests for MCP
func (s *Server) handleHTTP(w http.ResponseWriter, r *http.Request) {
	log.Printf("MCP: Received %s request from %s", r.Method, r.RemoteAddr)

	if r.Method != http.MethodPost {
		log.Printf("MCP: Method not allowed: %s", r.Method)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		log.Printf("MCP: Failed to read request body: %v", err)
		s.writeHTTPError(w, nil, -32700, "Failed to read request body")
		return
	}
	defer r.Body.Close()

	log.Printf("MCP: Request body: %s", string(body))

	var req Request
	if err := json.Unmarshal(body, &req); err != nil {
		log.Printf("MCP: Parse error: %v", err)
		s.writeHTTPError(w, nil, -32700, "Parse error")
		return
	}

	log.Printf("MCP: Handling method: %s (ID: %v)", req.Method, req.ID)
	resp := s.handleRequest(&req)

	respJSON, _ := json.Marshal(resp)
	log.Printf("MCP: Response for %s: %s", req.Method, string(respJSON))

	s.writeHTTPResponse(w, resp)
}

func (s *Server) handleRequest(req *Request) Response {
	switch req.Method {
	case "initialize":
		return s.handleInitialize(req)
	case "initialized":
		// No response needed for notification, return empty success
		return Response{JSONRPC: "2.0", ID: req.ID, Result: map[string]interface{}{}}
	case "tools/list":
		return s.handleToolsList(req)
	case "tools/call":
		return s.handleToolsCall(req)
	default:
		return s.makeError(req.ID, -32601, fmt.Sprintf("Method not found: %s", req.Method))
	}
}

func (s *Server) handleInitialize(req *Request) Response {
	result := InitializeResult{
		ProtocolVersion: "2024-11-05",
		ServerInfo: ServerInfo{
			Name:    "sreworker-mcp",
			Version: "1.0.0",
		},
		Capabilities: Capabilities{
			Tools: &ToolsCapability{},
		},
	}
	return s.makeResult(req.ID, result)
}

func (s *Server) handleToolsList(req *Request) Response {
	tools := []Tool{
		{
			Name:        "get_logs",
			Description: "Get logs from VictoriaLogs with optional Kubernetes filters. Uses LogsQL query format.",
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]Property{
					"start_time": {
						Type:        "string",
						Description: "Start time for log query (RFC3339 format, e.g., 2024-01-01T00:00:00Z)",
					},
					"end_time": {
						Type:        "string",
						Description: "End time for log query (RFC3339 format, e.g., 2024-01-01T01:00:00Z)",
					},
					"kubernetes_cluster": {
						Type:        "string",
						Description: "Optional: Filter by Kubernetes cluster name (maps to 'cluster' field in LogsQL)",
					},
					"kubernetes_pod_name": {
						Type:        "string",
						Description: "Optional: Filter by Kubernetes pod name (maps to 'kubernetes.pod_name' field in LogsQL)",
					},
				},
				Required: []string{"start_time", "end_time"},
			},
		},
		{
			Name:        "get_counters",
			Description: "Execute a Prometheus query against VictoriaMetrics and return counter/metric values",
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]Property{
					"prom_query": {
						Type:        "string",
						Description: "The PromQL query to execute (e.g., 'up{job=\"prometheus\"}')",
					},
				},
				Required: []string{"prom_query"},
			},
		},
		{
			Name:        "convert_timestamp",
			Description: "Convert a Unix timestamp (seconds since epoch) to RFC3339 format and calculate time ranges. Returns start_time (timestamp - offset_minutes) and end_time (timestamp + offset_minutes) in RFC3339 format.",
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]Property{
					"timestamp": {
						Type:        "string",
						Description: "Unix timestamp in seconds (e.g., '1770213613')",
					},
					"offset_minutes": {
						Type:        "string",
						Description: "Number of minutes to add/subtract for the time range (e.g., '10' for ±10 minutes). Defaults to '10'.",
					},
				},
				Required: []string{"timestamp"},
			},
		},
	}
	return s.makeResult(req.ID, ToolsListResult{Tools: tools})
}

func (s *Server) handleToolsCall(req *Request) Response {
	var params ToolCallParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		log.Printf("MCP: tools/call - Invalid params: %v", err)
		return s.makeError(req.ID, -32602, "Invalid params")
	}

	log.Printf("MCP: tools/call - Tool: %s, Arguments: %v", params.Name, params.Arguments)

	var result ToolResult
	switch params.Name {
	case "get_logs":
		result = s.getLogs(params.Arguments)
	case "get_counters":
		result = s.getCounters(params.Arguments)
	case "convert_timestamp":
		result = s.convertTimestamp(params.Arguments)
	default:
		log.Printf("MCP: tools/call - Unknown tool: %s", params.Name)
		return s.makeError(req.ID, -32602, fmt.Sprintf("Unknown tool: %s", params.Name))
	}

	log.Printf("MCP: tools/call - Tool %s completed, IsError: %v", params.Name, result.IsError)
	return s.makeResult(req.ID, result)
}

func (s *Server) getLogs(args map[string]interface{}) ToolResult {
	startTime, ok := args["start_time"].(string)
	if !ok || startTime == "" {
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: "Error: start_time is required"}},
			IsError: true,
		}
	}

	endTime, ok := args["end_time"].(string)
	if !ok || endTime == "" {
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: "Error: end_time is required"}},
			IsError: true,
		}
	}

	// Build LogsQL query with optional filters
	var filters []string
	if cluster, ok := args["kubernetes_cluster"].(string); ok && cluster != "" {
		filters = append(filters, fmt.Sprintf("cluster:%s", cluster))
	}
	if podName, ok := args["kubernetes_pod_name"].(string); ok && podName != "" {
		filters = append(filters, fmt.Sprintf("kubernetes.pod_name:%s", podName))
	}

	query := "*"
	if len(filters) > 0 {
		query = strings.Join(filters, " ")
	}

	// Query VictoriaLogs
	queryURL := fmt.Sprintf("%s/select/logsql/query", s.vlURL)
	params := url.Values{}
	params.Set("query", query)
	params.Set("start", startTime)
	params.Set("end", endTime)
	params.Set("limit", "1000")

	fullURL := queryURL + "?" + params.Encode()
	log.Printf("MCP: get_logs - Querying VictoriaLogs: %s", fullURL)

	resp, err := s.httpClient.Get(fullURL)
	if err != nil {
		log.Printf("MCP: get_logs - Error querying VictoriaLogs: %v", err)
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: fmt.Sprintf("Error querying logs: %v", err)}},
			IsError: true,
		}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Printf("MCP: get_logs - Error reading response: %v", err)
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: fmt.Sprintf("Error reading response: %v", err)}},
			IsError: true,
		}
	}

	if resp.StatusCode != http.StatusOK {
		log.Printf("MCP: get_logs - Error from VictoriaLogs (status %d): %s", resp.StatusCode, string(body))
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: fmt.Sprintf("Error from VictoriaMetrics (status %d): %s", resp.StatusCode, string(body))}},
			IsError: true,
		}
	}

	log.Printf("MCP: get_logs - Successfully retrieved %d bytes", len(body))
	return ToolResult{
		Content: []ContentBlock{{Type: "text", Text: string(body)}},
	}
}

func (s *Server) getCounters(args map[string]interface{}) ToolResult {
	promQuery, ok := args["prom_query"].(string)
	if !ok || promQuery == "" {
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: "Error: prom_query is required"}},
			IsError: true,
		}
	}

	// Query VictoriaMetrics Prometheus API
	queryURL := fmt.Sprintf("%s/api/v1/query", s.vmURL)
	params := url.Values{}
	params.Set("query", promQuery)

	fullURL := queryURL + "?" + params.Encode()
	log.Printf("MCP: get_counters - Querying VictoriaMetrics: %s", fullURL)

	resp, err := s.httpClient.Get(fullURL)
	if err != nil {
		log.Printf("MCP: get_counters - Error querying VictoriaMetrics: %v", err)
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: fmt.Sprintf("Error querying counters: %v", err)}},
			IsError: true,
		}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Printf("MCP: get_counters - Error reading response: %v", err)
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: fmt.Sprintf("Error reading response: %v", err)}},
			IsError: true,
		}
	}

	if resp.StatusCode != http.StatusOK {
		log.Printf("MCP: get_counters - Error from VictoriaMetrics (status %d): %s", resp.StatusCode, string(body))
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: fmt.Sprintf("Error from VictoriaMetrics (status %d): %s", resp.StatusCode, string(body))}},
			IsError: true,
		}
	}

	log.Printf("MCP: get_counters - Successfully retrieved %d bytes", len(body))
	// Parse and format the response
	var promResp struct {
		Status string `json:"status"`
		Data   struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Metric map[string]string `json:"metric"`
				Value  []interface{}     `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &promResp); err != nil {
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: string(body)}},
		}
	}

	// Format results nicely
	var output strings.Builder
	output.WriteString(fmt.Sprintf("Query: %s\n", promQuery))
	output.WriteString(fmt.Sprintf("Status: %s\n", promResp.Status))
	output.WriteString(fmt.Sprintf("Result Type: %s\n", promResp.Data.ResultType))
	output.WriteString(fmt.Sprintf("Results: %d\n\n", len(promResp.Data.Result)))

	for i, result := range promResp.Data.Result {
		output.WriteString(fmt.Sprintf("--- Result %d ---\n", i+1))
		output.WriteString("Labels:\n")
		for k, v := range result.Metric {
			output.WriteString(fmt.Sprintf("  %s: %s\n", k, v))
		}
		if len(result.Value) >= 2 {
			output.WriteString(fmt.Sprintf("Value: %v\n", result.Value[1]))
		}
		output.WriteString("\n")
	}

	return ToolResult{
		Content: []ContentBlock{{Type: "text", Text: output.String()}},
	}
}

func (s *Server) convertTimestamp(args map[string]interface{}) ToolResult {
	timestampStr, ok := args["timestamp"].(string)
	if !ok || timestampStr == "" {
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: "Error: timestamp is required"}},
			IsError: true,
		}
	}

	// Parse Unix timestamp
	var timestamp int64
	_, err := fmt.Sscanf(timestampStr, "%d", &timestamp)
	if err != nil {
		return ToolResult{
			Content: []ContentBlock{{Type: "text", Text: fmt.Sprintf("Error: invalid timestamp format: %v", err)}},
			IsError: true,
		}
	}

	// Get offset (default to 10 minutes)
	offsetMinutes := int64(10)
	if offsetStr, ok := args["offset_minutes"].(string); ok && offsetStr != "" {
		_, err := fmt.Sscanf(offsetStr, "%d", &offsetMinutes)
		if err != nil {
			return ToolResult{
				Content: []ContentBlock{{Type: "text", Text: fmt.Sprintf("Error: invalid offset_minutes format: %v", err)}},
				IsError: true,
			}
		}
	}

	// Convert timestamp to time.Time
	t := time.Unix(timestamp, 0).UTC()

	// Calculate start and end times
	startTime := t.Add(-time.Duration(offsetMinutes) * time.Minute)
	endTime := t.Add(time.Duration(offsetMinutes) * time.Minute)

	// Format as RFC3339
	result := fmt.Sprintf("Timestamp: %d\nConverted: %s\nStart time (--%d min): %s\nEnd time (+%d min): %s",
		timestamp,
		t.Format(time.RFC3339),
		offsetMinutes,
		startTime.Format(time.RFC3339),
		offsetMinutes,
		endTime.Format(time.RFC3339))

	log.Printf("MCP: convert_timestamp - Converted %d to %s (range: %s to %s)",
		timestamp, t.Format(time.RFC3339), startTime.Format(time.RFC3339), endTime.Format(time.RFC3339))

	return ToolResult{
		Content: []ContentBlock{{Type: "text", Text: result}},
	}
}

// makeResult creates a successful JSON-RPC response
func (s *Server) makeResult(id interface{}, result interface{}) Response {
	return Response{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	}
}

// makeError creates an error JSON-RPC response
func (s *Server) makeError(id interface{}, code int, message string) Response {
	return Response{
		JSONRPC: "2.0",
		ID:      id,
		Error: &RPCError{
			Code:    code,
			Message: message,
		},
	}
}

// writeHTTPResponse writes a JSON-RPC response to the HTTP response writer
func (s *Server) writeHTTPResponse(w http.ResponseWriter, resp Response) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// writeHTTPError writes a JSON-RPC error response to the HTTP response writer
func (s *Server) writeHTTPError(w http.ResponseWriter, id interface{}, code int, message string) {
	resp := s.makeError(id, code, message)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}
