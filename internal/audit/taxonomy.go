package audit

// Action represents a standardized audit event code.
type Action string

const (
	// Conflict & Deletion Decisions
	ActionConflictResolved Action = "CONFLICT_RESOLVED"
	ActionDeletionAccepted Action = "DELETION_ACCEPTED"
	ActionDeletionRestored Action = "DELETION_RESTORED"
	ActionReviewDismissed  Action = "REVIEW_SESSION_DISMISSED"

	// Sync Operations
	ActionSyncExecuted        Action = "SYNC_EXECUTED"
	ActionSyncAborted         Action = "SYNC_ABORTED"
	ActionRollbackExecuted    Action = "ROLLBACK_EXECUTED"
	ActionDedupeExecuted      Action = "DEDUPE_EXECUTED"
	ActionDedupeBatchExecuted Action = "DEDUPE_BATCH_EXECUTED"

	// Deep Integrity Verification
	ActionIntegrityVerified      Action = "INTEGRITY_VERIFIED"
	ActionIntegrityDriftDetected Action = "INTEGRITY_DRIFT_DETECTED"

	// Configuration & Remote Auth Lifecycle
	ActionConfigUpdated     Action = "CONFIG_UPDATED"
	ActionOAuthReconnected  Action = "OAUTH_RECONNECTED"
	ActionCanaryProvisioned Action = "CANARY_PROVISIONED"
	ActionPolicyViolated    Action = "POLICY_VIOLATED"
	ActionGenesisCheckpoint Action = "GENESIS_CHECKPOINT"
	ActionRemoteCreated     Action = "REMOTE_CREATED"
	ActionRemoteDeleted     Action = "REMOTE_DELETED"
	ActionRemoteCleanedUp   Action = "REMOTE_CLEANED_UP"
	ActionBackupExported    Action = "BACKUP_EXPORTED"
	ActionBackupRestored    Action = "BACKUP_RESTORED"

	// Profile Lifecycle
	ActionProfileCreated    Action = "PROFILE_CREATED"
	ActionProfileUpdated    Action = "PROFILE_UPDATED"
	ActionProfileDeleted    Action = "PROFILE_DELETED"
	ActionProfileCloned     Action = "PROFILE_CLONED"
	ActionProfileRolledBack Action = "PROFILE_ROLLED_BACK"

	// Workspace Staging Operations
	ActionWorkspaceItemMoved         Action = "WORKSPACE_ITEM_MOVED"
	ActionWorkspaceDirPurged         Action = "WORKSPACE_DIR_PURGED"
	ActionWorkspaceDirCreated        Action = "WORKSPACE_DIR_CREATED"
	ActionWorkspaceFileUploaded      Action = "WORKSPACE_FILE_UPLOADED"
	ActionWorkspaceItemCopied        Action = "WORKSPACE_ITEM_COPIED"
	ActionWorkspaceItemDeleted       Action = "WORKSPACE_ITEM_DELETED"
	ActionPublicLinkGenerated        Action = "PUBLIC_LINK_GENERATED"
	ActionWorkspacePublicLinkShared  Action = "WORKSPACE_PUBLICLINK_SHARED"
	ActionWorkspacePublicLinkRevoked Action = "WORKSPACE_PUBLICLINK_REVOKED"

	// Unified Async Transfer Engine Operations
	ActionTransferDryRun    Action = "TRANSFER_DRY_RUN"
	ActionTransferStarted   Action = "TRANSFER_STARTED"
	ActionTransferDeferred  Action = "TRANSFER_DEFERRED"
	ActionTransferCompleted Action = "TRANSFER_COMPLETED"
	ActionTransferFailed    Action = "TRANSFER_FAILED"
	ActionTransferCancelled Action = "TRANSFER_CANCELLED"
)
