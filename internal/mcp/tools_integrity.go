package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func (s *Server) registerIntegrityTools() {
	s.mcpServer.AddTool(
		mcp.NewTool("bisync_verify_integrity",
			mcp.WithDescription("Initiate or inspect deep parity and cryptcheck verification between local and remote storage for a profile"),
			mcp.WithString("profile_id", mcp.Required(), mcp.Description("Target profile ID")),
			mcp.WithString("action", mcp.DefaultString("start"), mcp.Description("Verification action: 'start' to launch check or 'status' to retrieve latest results")),
			mcp.WithBoolean("download", mcp.DefaultBool(false), mcp.Description("Download file data for hash calculation when remote lacks native hash support")),
			mcp.WithBoolean("one_way", mcp.DefaultBool(false), mcp.Description("Check only local-to-remote direction")),
			mcp.WithBoolean("force", mcp.DefaultBool(false), mcp.Description("Force verification even if safety checks or frequency thresholds apply")),
		),
		s.handleVerifyIntegrity,
	)

	s.mcpServer.AddTool(
		mcp.NewTool("bisync_simulate_filters",
			mcp.WithDescription("Simulate Rclone filter and exclude rules against local directory or remote tree to preview matched items"),
			mcp.WithString("profile_id", mcp.Required(), mcp.Description("Target profile ID to test filters against")),
			mcp.WithString("subpath", mcp.Description("Optional subpath relative to profile root to limit scope")),
			mcp.WithBoolean("remote_side", mcp.DefaultBool(false), mcp.Description("Simulate against remote directory listing instead of local storage")),
		),
		s.handleSimulateFilters,
	)
}

func (s *Server) handleVerifyIntegrity(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if s.container == nil || s.container.IntegrityService == nil {
		return mcp.NewToolResultError("IntegrityService is not initialized"), nil
	}

	profileID, err := req.RequireString("profile_id")
	if err != nil {
		return mcp.NewToolResultError("missing required parameter 'profile_id'"), nil
	}

	action := strings.ToLower(strings.TrimSpace(req.GetString("action", "start")))
	if action == "status" {
		res, statErr := s.container.IntegrityService.GetIntegrityStatus(profileID)
		if statErr != nil {
			return mcp.NewToolResultError(fmt.Sprintf("integrity status error: %v", statErr)), nil
		}
		return jsonResult(res)
	}

	download := req.GetBool("download", false)
	oneWay := req.GetBool("one_way", false)
	force := req.GetBool("force", false)

	checkReq := models.IntegrityCheckRequest{
		ProfileID: profileID,
		Download:  download,
		OneWay:    oneWay,
		Force:     force,
	}

	res, checkErr := s.container.IntegrityService.StartIntegrityCheck(ctx, checkReq, "mcp")
	if checkErr != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to start integrity check: %v", checkErr)), nil
	}

	return jsonResult(res)
}

func (s *Server) handleSimulateFilters(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if s.container == nil || s.container.FilterSimulatorService == nil {
		return mcp.NewToolResultError("FilterSimulatorService is not initialized"), nil
	}

	profileID, err := req.RequireString("profile_id")
	if err != nil {
		return mcp.NewToolResultError("missing required parameter 'profile_id'"), nil
	}

	subpath := req.GetString("subpath", "")
	if hasPathTraversal(subpath) || strings.HasPrefix(strings.TrimSpace(subpath), "-") {
		return mcp.NewToolResultError("subpath traversal or leading hyphen forbidden"), nil
	}
	remoteSide := req.GetBool("remote_side", false)

	filterRules := extractStringSliceArg(req.Params.Arguments, "filter_rules")
	excludePatterns := extractStringSliceArg(req.Params.Arguments, "exclude_patterns")

	simReq := models.FilterSimulationRequest{
		ProfileID:       profileID,
		SubPath:         subpath,
		RemoteSide:      remoteSide,
		FilterRules:     filterRules,
		ExcludePatterns: excludePatterns,
	}

	res, simErr := s.container.FilterSimulatorService.Simulate(ctx, simReq)
	if simErr != nil {
		return mcp.NewToolResultError(fmt.Sprintf("filter simulation failed: %v", simErr)), nil
	}

	return jsonResult(res)
}
