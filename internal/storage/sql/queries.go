// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sql

// queryRegistry holds all SQL queries used by the storage.
// It allows for driver-specific overrides and keeps SQL logic separated from Go code.
type queryRegistry struct {
	driver string
}

func newQueryRegistry(driver string) *queryRegistry {
	return &queryRegistry{driver: driver}
}

// get returns the query for the given key, favoring driver-specific versions if they exist.
func (r *queryRegistry) get(key string) string {
	if driverQueries, ok := driverOverrides[r.driver]; ok {
		if q, ok := driverQueries[key]; ok {
			return q
		}
	}
	return commonQueries[key]
}

const (
	// Table creation
	QueryInitSourcesTable            = "InitSourcesTable"
	QueryInitSinksTable              = "InitSinksTable"
	QueryInitUsersTable              = "InitUsersTable"
	QueryInitVHostsTable             = "InitVHostsTable"
	QueryInitVHostSecretsTable       = "InitVHostSecretsTable"
	QueryInitMLModelsTable           = "InitMLModelsTable"
	QueryInitMLScriptsTable          = "InitMLScriptsTable"
	QueryInitMLBlobsTable            = "InitMLBlobsTable"
	QueryInitMLQuotasTable           = "InitMLQuotasTable"
	QueryInitMLPredictionLogsTable   = "InitMLPredictionLogsTable"
	QueryInitMLSchedulesTable        = "InitMLSchedulesTable"
	QueryInitMLFeedbackTable         = "InitMLFeedbackTable"
	QueryInitMLJobsTable             = "InitMLJobsTable"
	QueryInitMLJobResultsTable       = "InitMLJobResultsTable"
	QueryInitAIBudgetsTable          = "InitAIBudgetsTable"
	QueryInitAIUsageTable            = "InitAIUsageTable"
	QueryInitAgentsTable             = "InitAgentsTable"
	QueryInitDeadLettersTable        = "InitDeadLettersTable"
	QueryInitWorkflowErrorsTable     = "InitWorkflowErrorsTable"
	QueryInitWorkersTable            = "InitWorkersTable"
	QueryInitLogsTable               = "InitLogsTable"
	QueryInitWorkflowsTable          = "InitWorkflowsTable"
	QueryInitWorkflowNodeStatesTable = "InitWorkflowNodeStatesTable"
	QueryInitWebhookRequestsTable    = "InitWebhookRequestsTable"
	QueryInitSettingsTable           = "InitSettingsTable"
	QueryInitAuditLogsTable          = "InitAuditLogsTable"
	QueryInitSchemasTable            = "InitSchemasTable"
	QueryInitMessageTraceStepsTable  = "InitMessageTraceStepsTable"
	QueryInitWorkflowVersionsTable   = "InitWorkflowVersionsTable"
	QueryInitOutboxTable             = "InitOutboxTable"
	QueryInitWorkspacesTable         = "InitWorkspacesTable"
	QueryInitPluginsTable            = "InitPluginsTable"
	QueryInitApprovalsTable          = "InitApprovalsTable"

	// Upserts
	QueryUpdateNodeState = "UpdateNodeState"
	QuerySaveSetting     = "SaveSetting"

	// Sources
	QueryListSources        = "ListSources"
	QueryCountSources       = "CountSources"
	QueryCreateSource       = "CreateSource"
	QueryUpdateSource       = "UpdateSource"
	QueryUpdateSourceStatus = "UpdateSourceStatus"
	QueryUpdateSourceState  = "UpdateSourceState"
	QueryUpdateSourceSample = "UpdateSourceSample"
	QueryDeleteSource       = "DeleteSource"
	QueryGetSource          = "GetSource"

	// Sinks
	QueryListSinks        = "ListSinks"
	QueryCountSinks       = "CountSinks"
	QueryCreateSink       = "CreateSink"
	QueryUpdateSink       = "UpdateSink"
	QueryUpdateSinkStatus = "UpdateSinkStatus"
	QueryDeleteSink       = "DeleteSink"
	QueryGetSink          = "GetSink"

	// Users
	QueryListUsers            = "ListUsers"
	QueryCountUsers           = "CountUsers"
	QueryCreateUser           = "CreateUser"
	QueryUpdateUser           = "UpdateUser"
	QueryUpdateUserNoPassword = "UpdateUserNoPassword"
	QueryDeleteUser           = "DeleteUser"
	QueryGetUser              = "GetUser"
	QueryGetUserByUsername    = "GetUserByUsername"
	QueryGetUserByEmail       = "GetUserByEmail"

	// VHosts
	QueryListVHosts  = "ListVHosts"
	QueryCountVHosts = "CountVHosts"
	QueryCreateVHost = "CreateVHost"
	QueryUpdateVHost = "UpdateVHost"
	QueryDeleteVHost = "DeleteVHost"
	QueryGetVHost    = "GetVHost"

	// VHost secrets. These are names of queries, not credentials: gosec's G101
	// goes by the word "Secret" in the identifier.
	QueryListVHostSecrets   = "ListVHostSecrets"
	QueryGetVHostSecret     = "GetVHostSecret"
	QueryInsertVHostSecret  = "InsertVHostSecret"  //nolint:gosec // G101: a query name
	QueryUpdateVHostSecret  = "UpdateVHostSecret"  //nolint:gosec // G101: a query name
	QueryDeleteVHostSecret  = "DeleteVHostSecret"  //nolint:gosec // G101: a query name
	QueryDeleteVHostSecrets = "DeleteVHostSecrets" //nolint:gosec // G101: a query name

	QueryListMLModels          = "ListMLModels"
	QueryGetMLModel            = "GetMLModel"
	QueryInsertMLModel         = "InsertMLModel"
	QueryUpdateMLModel         = "UpdateMLModel"
	QuerySetMLModelServingKey  = "SetMLModelServingKey"
	QueryDeleteMLModel         = "DeleteMLModel"
	QueryDeleteMLModelsOfVHost = "DeleteMLModelsOfVHost"

	QueryGetMLQuotas    = "GetMLQuotas"
	QueryInsertMLQuotas = "InsertMLQuotas"
	QueryUpdateMLQuotas = "UpdateMLQuotas"
	QueryDeleteMLQuotas = "DeleteMLQuotas"

	QueryListMLSchedules          = "ListMLSchedules"
	QueryGetMLSchedule            = "GetMLSchedule"
	QueryInsertMLSchedule         = "InsertMLSchedule"
	QueryUpdateMLSchedule         = "UpdateMLSchedule"
	QueryDeleteMLSchedule         = "DeleteMLSchedule"
	QuerySetMLScheduleRun         = "SetMLScheduleRun"
	QueryClaimMLSchedule          = "ClaimMLSchedule"
	QueryReleaseMLSchedule        = "ReleaseMLSchedule"
	QueryDeleteMLSchedulesOfVHost = "DeleteMLSchedulesOfVHost"
	QueryInsertMLFeedback         = "InsertMLFeedback"
	QueryCountMLFeedback          = "CountMLFeedback"
	QueryDeleteMLFeedbackOfModel  = "DeleteMLFeedbackOfModel"
	QueryDeleteMLFeedbackOfVHost  = "DeleteMLFeedbackOfVHost"

	QueryInsertMLPredictionLog         = "InsertMLPredictionLog"
	QueryListMLPredictionLogs          = "ListMLPredictionLogs"
	QueryPurgeMLPredictionLogsOfModel  = "PurgeMLPredictionLogsOfModel"
	QueryPurgeMLPredictionLogsOfVHost  = "PurgeMLPredictionLogsOfVHost"
	QueryPurgeMLPredictionLogs         = "PurgeMLPredictionLogs"
	QueryDeleteMLPredictionLogsOfModel = "DeleteMLPredictionLogsOfModel"
	QueryDeleteMLPredictionLogsOfVHost = "DeleteMLPredictionLogsOfVHost"

	QueryGetAIBudget             = "GetAIBudget"
	QueryInsertAIBudget          = "InsertAIBudget"
	QueryUpdateAIBudget          = "UpdateAIBudget"
	QueryDeleteAIBudget          = "DeleteAIBudget"
	QueryInsertAgent             = "InsertAgent"
	QueryGetAgent                = "GetAgent"
	QueryListAgents              = "ListAgents"
	QueryListAllAgents           = "ListAllAgents"
	QueryUpdateAgentDevices      = "UpdateAgentDevices"
	QueryUpdateAgentStatus       = "UpdateAgentStatus"
	QueryUpdateAgentToken        = "UpdateAgentToken"
	QueryDeleteAgent             = "DeleteAgent"
	QueryDeleteAgentsOfVHost     = "DeleteAgentsOfVHost"
	QueryAddAIUsage              = "AddAIUsage"
	QueryInsertAIUsage           = "InsertAIUsage"
	QueryGetAIUsage              = "GetAIUsage"
	QueryListAIUsage             = "ListAIUsage"
	QueryMarkAIUsageTokensWarned = "MarkAIUsageTokensWarned"
	QueryMarkAIUsageCostWarned   = "MarkAIUsageCostWarned"
	QueryDeleteAIUsageOfVHost    = "DeleteAIUsageOfVHost"

	// Dead letters
	QueryInsertDeadLetter        = "InsertDeadLetter"
	QueryInsertWorkflowError     = "InsertWorkflowError"
	QueryUpdateWorkflowError     = "UpdateWorkflowError"
	QuerySelectWorkflowErrors    = "SelectWorkflowErrors"
	QueryFixWorkflowError        = "FixWorkflowError"
	QueryPurgeWorkflowErrors     = "PurgeWorkflowErrors"
	QueryGetDeadLetter           = "GetDeadLetter"
	QueryListDeadLetters         = "ListDeadLetters"
	QueryCountDeadLetters        = "CountDeadLetters"
	QuerySettleDeadLetter        = "SettleDeadLetter"
	QueryDeadLetterTopError      = "DeadLetterTopError"
	QueryPurgeDeadLetters        = "PurgeDeadLetters"
	QuerySetDeadLetterHistory    = "SetDeadLetterHistory"
	QueryFindDeadLetterGroup     = "FindDeadLetterGroup"
	QueryUpdateDeadLetter        = "UpdateDeadLetter"
	QuerySumDeadLetterAttempts   = "SumDeadLetterAttempts"
	QueryListRetrainingMLModels  = "ListRetrainingMLModels"
	QuerySetMLModelRetrain       = "SetMLModelRetrain"
	QuerySetMLModelRetrainStatus = "SetMLModelRetrainStatus"
	QueryClaimMLModelTraining    = "ClaimMLModelTraining"
	QuerySetMLModelScoring       = "SetMLModelScoring"
	QueryReleaseMLModelTraining  = "ReleaseMLModelTraining"
	QueryListMLScripts           = "ListMLScripts"
	QueryListMLScriptVersions    = "ListMLScriptVersions"
	QueryGetLatestMLScript       = "GetLatestMLScript"
	QueryInsertMLScript          = "InsertMLScript"
	QueryDeleteMLScript          = "DeleteMLScript"
	QueryDeleteMLScriptsOfVHost  = "DeleteMLScriptsOfVHost"

	// The built-in ML engine's blobs
	QueryInsertMLBlobChunk = "InsertMLBlobChunk"
	QueryDeleteMLBlob      = "DeleteMLBlob"
	QueryCountMLBlob       = "CountMLBlob"
	QueryGetMLBlob         = "GetMLBlob"
	QueryListMLBlobs       = "ListMLBlobs"
	QueryListMLBlobsData   = "ListMLBlobsData"
	QueryCountMLBlobs      = "CountMLBlobs"
	QueryDeleteMLBlobs     = "DeleteMLBlobs"

	// ML jobs
	QueryInsertMLJob             = "InsertMLJob"
	QueryGetMLJob                = "GetMLJob"
	QueryGetMLJobVHost           = "GetMLJobVHost"
	QueryGetMLJobCallbackURL     = "GetMLJobCallbackURL"
	QueryListMLJobs              = "ListMLJobs"
	QueryCountMLJobs             = "CountMLJobs"
	QueryMLJobClaimCandidates    = "MLJobClaimCandidates"
	QueryClaimMLJob              = "ClaimMLJob"
	QueryUpdateMLJobProgress     = "UpdateMLJobProgress"
	QueryMLJobCancelRequested    = "MLJobCancelRequested"
	QueryFinishMLJob             = "FinishMLJob"
	QueryCancelQueuedMLJob       = "CancelQueuedMLJob"
	QueryRequestMLJobCancel      = "RequestMLJobCancel"
	QueryMLJobCallbackCandidates = "MLJobCallbackCandidates"
	QueryClaimMLJobCallback      = "ClaimMLJobCallback"
	QueryRecordMLJobCallback     = "RecordMLJobCallback"
	QueryInsertMLJobResult       = "InsertMLJobResult"
	QueryGetMLJobResult          = "GetMLJobResult"
	QueryDeleteMLJobResult       = "DeleteMLJobResult"
	QueryDeleteExpiredMLJobs     = "DeleteExpiredMLJobs"
	QueryDeleteExpiredMLResults  = "DeleteExpiredMLJobResults"
	QueryDeleteMLJobsOfVHost     = "DeleteMLJobsOfVHost"
	QueryDeleteMLResultsOfVHost  = "DeleteMLJobResultsOfVHost"

	// Workflows
	QueryListWorkflows        = "ListWorkflows"
	QueryCountWorkflows       = "CountWorkflows"
	QueryCreateWorkflow       = "CreateWorkflow"
	QueryUpdateWorkflow       = "UpdateWorkflow"
	QueryUpdateWorkflowStatus = "UpdateWorkflowStatus"
	QueryUpdateWorkflowStats  = "UpdateWorkflowStats"
	QueryDeleteWorkflow       = "DeleteWorkflow"
	QueryGetWorkflow          = "GetWorkflow"
	QueryAcquireLease         = "AcquireLease"
	QueryRenewLease           = "RenewLease"
	QueryReleaseLease         = "ReleaseLease"

	// Workspaces
	QueryListWorkspaces  = "ListWorkspaces"
	QueryCreateWorkspace = "CreateWorkspace"
	QueryUpdateWorkspace = "UpdateWorkspace"
	QueryDeleteWorkspace = "DeleteWorkspace"
	QueryGetWorkspace    = "GetWorkspace"

	// Clearing membership is three statements because workspace_id lives on
	// three tables; there is no FK to cascade from.
	QueryClearWorkflowWorkspace = "ClearWorkflowWorkspace"
	QueryClearSourceWorkspace   = "ClearSourceWorkspace"
	QueryClearSinkWorkspace     = "ClearSinkWorkspace"

	// Workers
	QueryListWorkers     = "ListWorkers"
	QueryCountWorkers    = "CountWorkers"
	QueryCreateWorker    = "CreateWorker"
	QueryUpdateWorker    = "UpdateWorker"
	QueryUpdateHeartbeat = "UpdateHeartbeat"
	QueryDeleteWorker    = "DeleteWorker"
	QueryGetWorker       = "GetWorker"

	// Logs
	QueryListLogs   = "ListLogs"
	QueryCountLogs  = "CountLogs"
	QueryCreateLog  = "CreateLog"
	QueryDeleteLogs = "DeleteLogs"

	// Settings
	QueryGetSetting = "GetSetting"

	// Audit Logs
	QueryCreateAuditLog             = "CreateAuditLog"
	QueryListAuditLogs              = "ListAuditLogs"
	QueryCountAuditLogs             = "CountAuditLogs"
	QueryPurgeAuditLogs             = "PurgeAuditLogs"
	QueryPurgeMessageTraces         = "PurgeMessageTraces"
	QueryPurgeWorkflowTraceSteps    = "PurgeWorkflowTraceSteps"
	QueryPurgeWorkflowTraceParents  = "PurgeWorkflowTraceParents"
	QueryDeleteWorkflowTraceSteps   = "DeleteWorkflowTraceSteps"
	QueryDeleteWorkflowTraceParents = "DeleteWorkflowTraceParents"
	QueryDistinctTraceWorkflows     = "DistinctTraceWorkflows"

	// Webhook Requests
	QueryCreateWebhookRequest  = "CreateWebhookRequest"
	QueryListWebhookRequests   = "ListWebhookRequests"
	QueryCountWebhookRequests  = "CountWebhookRequests"
	QueryGetWebhookRequest     = "GetWebhookRequest"
	QueryDeleteWebhookRequests = "DeleteWebhookRequests"

	// Form Submissions
	QueryInitFormSubmissionsTable   = "InitFormSubmissionsTable"
	QueryCreateFormSubmission       = "CreateFormSubmission"
	QueryListFormSubmissions        = "ListFormSubmissions"
	QueryCountFormSubmissions       = "CountFormSubmissions"
	QueryGetFormSubmission          = "GetFormSubmission"
	QueryUpdateFormSubmissionStatus = "UpdateFormSubmissionStatus"
	QueryDeleteFormSubmissions      = "DeleteFormSubmissions"

	// Schemas
	QueryListSchemas     = "ListSchemas"
	QueryListAllSchemas  = "ListAllSchemas"
	QueryGetSchema       = "GetSchema"
	QueryGetLatestSchema = "GetLatestSchema"
	QueryCreateSchema    = "CreateSchema"

	// Tracing
	QueryRecordTraceStep = "RecordTraceStep"
	QueryGetMessageTrace = "GetMessageTrace"

	// Workflow Versioning
	QueryCreateWorkflowVersion = "CreateWorkflowVersion"
	QueryListWorkflowVersions  = "ListWorkflowVersions"
	QueryGetWorkflowVersion    = "GetWorkflowVersion"

	// Outbox
	QueryCreateOutboxItem = "CreateOutboxItem"
	QueryListOutboxItems  = "ListOutboxItems"
	QueryDeleteOutboxItem = "DeleteOutboxItem"
	QueryUpdateOutboxItem = "UpdateOutboxItem"

	// Marketplace
	QueryListPlugins     = "ListPlugins"
	QueryGetPlugin       = "GetPlugin"
	QueryCreatePlugin    = "CreatePlugin"
	QueryUpdatePlugin    = "UpdatePlugin"
	QueryInstallPlugin   = "InstallPlugin"
	QueryUninstallPlugin = "UninstallPlugin"

	// Approvals
	QueryListApprovals        = "ListApprovals"
	QueryCountApprovals       = "CountApprovals"
	QueryCreateApproval       = "CreateApproval"
	QueryGetApproval          = "GetApproval"
	QueryUpdateApprovalStatus = "UpdateApprovalStatus"
	QueryDeleteApproval       = "DeleteApproval"

	QueryInitSuspendedMessagesTable = "InitSuspendedMessagesTable"
	QueryCreateSuspendedMessage     = "CreateSuspendedMessage"
	QueryListSuspendedMessages      = "ListSuspendedMessages"
	QueryDeleteSuspendedMessage     = "DeleteSuspendedMessage"

	QueryInitMessageTracesTable   = "InitMessageTracesTable"
	QueryUpsertMessageTrace       = "UpsertMessageTrace"
	QueryListMessageTracesKeyset  = "ListMessageTracesKeyset"
	QueryListMessageTracesOffset  = "ListMessageTracesOffset"
	QueryPurgeMessageTraceParents = "PurgeMessageTraceParents"
	QueryRecordTraceStepLegacyID  = "RecordTraceStepLegacyID"

	QueryInitDashboardHistoryTable = "InitDashboardHistoryTable"
	QueryRecordDashboardSample     = "RecordDashboardSample"
	QueryGetDashboardHistory       = "GetDashboardHistory"
	QueryPurgeDashboardHistory     = "PurgeDashboardHistory"
)

var commonQueries = map[string]string{
	QueryInitSourcesTable: `CREATE TABLE IF NOT EXISTS sources (
            id TEXT PRIMARY KEY,
            name TEXT NOT NULL UNIQUE,
            type TEXT,
            vhost TEXT,
            active BOOLEAN DEFAULT FALSE,
            status TEXT,
            worker_id TEXT,
            workspace_id TEXT,
            config TEXT,
            state TEXT,
            sample TEXT,
            created_at TIMESTAMP
        )`,
	QueryInitSinksTable: `CREATE TABLE IF NOT EXISTS sinks (
            id TEXT PRIMARY KEY,
            name TEXT NOT NULL UNIQUE,
            type TEXT,
            vhost TEXT,
            active BOOLEAN DEFAULT FALSE,
            status TEXT,
            worker_id TEXT,
            workspace_id TEXT,
            config TEXT,
            created_at TIMESTAMP
        )`,
	QueryInitUsersTable: `CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT UNIQUE,
			password TEXT,
			full_name TEXT,
			email TEXT,
			role TEXT,
			vhosts TEXT,
			two_factor_enabled BOOLEAN DEFAULT FALSE,
			two_factor_secret TEXT,
			created_at TIMESTAMP
		)`,
	QueryInitVHostsTable: `CREATE TABLE IF NOT EXISTS vhosts (
			id TEXT PRIMARY KEY,
			name TEXT UNIQUE,
			description TEXT,
			created_at TIMESTAMP
		)`,
	// id is vhost + "/" + name. A secret name cannot hold a slash, so the last
	// one always separates them, and a single TEXT key is what every dialect
	// here already accepts.
	QueryInitVHostSecretsTable: `CREATE TABLE IF NOT EXISTS vhost_secrets (
			id TEXT PRIMARY KEY,
			vhost TEXT,
			name TEXT,
			value TEXT,
			updated_by TEXT,
			created_at TIMESTAMP,
			updated_at TIMESTAMP
		)`,
	// id is vhost + "/" + name, as for vhost_secrets: a model name cannot hold
	// a slash. spec is the model's definition as JSON, so a new field on a
	// model is not a schema change. retrain and retrain_status are JSON too,
	// in columns of their own so that saving a definition leaves them alone,
	// as it does serving_key_hash. training_owner and training_until are the
	// claim one Hermod holds while it trains the model. scoring is where its
	// predictions are computed, also kept apart from the definition: training
	// saves a definition it read before a training that takes minutes.
	QueryInitMLModelsTable: `CREATE TABLE IF NOT EXISTS ml_models (
			id TEXT PRIMARY KEY,
			vhost TEXT,
			name TEXT,
			spec TEXT,
			serving_key_hash TEXT,
			updated_by TEXT,
			created_at TIMESTAMP,
			updated_at TIMESTAMP,
			retrain TEXT,
			retrain_status TEXT,
			training_owner TEXT,
			training_until TIMESTAMP,
			scoring TEXT
		)`,
	// One row per script version. id is vhost + "/" + name + "/" + version,
	// so two saves racing for the same next version cannot both land.
	QueryInitMLScriptsTable: `CREATE TABLE IF NOT EXISTS ml_scripts (
			id TEXT PRIMARY KEY,
			vhost TEXT,
			name TEXT,
			version INTEGER,
			sha256 TEXT,
			source TEXT,
			description TEXT,
			created_by TEXT,
			created_at TIMESTAMP
		)`,
	// The built-in ML engine's datasets and model versions
	// (storage.MLBlobStore), one row per chunk of at most
	// storage.MLBlobChunkBytes. id is vhost + "/" + key + "#" + chunk; every
	// chunk of a blob carries how many there are and the blob's size, and
	// listings read chunk 0.
	QueryInitMLBlobsTable: `CREATE TABLE IF NOT EXISTS ml_blobs (
			id TEXT PRIMARY KEY,
			vhost TEXT NOT NULL,
			blob_key TEXT NOT NULL,
			chunk INTEGER NOT NULL,
			chunks INTEGER NOT NULL,
			size BIGINT NOT NULL,
			data BLOB,
			updated_at TIMESTAMP NOT NULL
		)`,
	// One row per asynchronous ML job. request and result are JSON; a result
	// too large for the row goes to ml_job_results and result_ref says so.
	// claimed_by and claim_until are the claim one Hermod holds while it runs
	// the job or sends its callback, as training_owner and training_until are
	// on ml_models: a claim not renewed in time is taken over, which is how a
	// job outlives the Hermod that started it. Every job expires_at seven days
	// after it was made, when the purge removes it.
	QueryInitMLJobsTable: `CREATE TABLE IF NOT EXISTS ml_jobs (
			id TEXT PRIMARY KEY,
			vhost TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'queued',
			progress REAL NOT NULL DEFAULT 0,
			progress_message TEXT,
			request TEXT,
			result TEXT,
			result_ref TEXT,
			error TEXT,
			callback_url TEXT,
			callback_status TEXT,
			callback_attempts INTEGER DEFAULT 0,
			callback_next_at TIMESTAMP,
			callback_error TEXT,
			caller_kind TEXT,
			created_by TEXT,
			cancel_requested BOOLEAN DEFAULT FALSE,
			attempts INTEGER DEFAULT 0,
			claimed_by TEXT,
			claim_until TIMESTAMP,
			created_at TIMESTAMP NOT NULL,
			started_at TIMESTAMP,
			finished_at TIMESTAMP,
			expires_at TIMESTAMP NOT NULL
		)`,
	// A job's result when it is too large to keep on the job. job_id is the
	// job's id; vhost is kept so every read is scoped to one vhost.
	QueryInitMLJobResultsTable: `CREATE TABLE IF NOT EXISTS ml_job_results (
			job_id TEXT PRIMARY KEY,
			vhost TEXT NOT NULL DEFAULT '',
			result TEXT,
			expires_at TIMESTAMP NOT NULL
		)`,
	// One row per vhost that has quotas set; spec is the quotas as JSON, so a
	// new quota is not a schema change.
	QueryInitMLQuotasTable: `CREATE TABLE IF NOT EXISTS ml_quotas (
			vhost TEXT PRIMARY KEY,
			spec TEXT,
			updated_by TEXT,
			updated_at TIMESTAMP
		)`,
	// One row per scheduled dataset refresh or model build. id is vhost + "/"
	// + kind + "/" + name; spec is the kind's definition as JSON, so a new
	// option is not a schema change. owner and owner_until claim a run across
	// servers, as ml_models' training_owner does a training.
	QueryInitMLSchedulesTable: `CREATE TABLE IF NOT EXISTS ml_schedules (
			id TEXT PRIMARY KEY,
			vhost TEXT,
			kind TEXT,
			name TEXT,
			schedule TEXT,
			spec TEXT,
			last_run TIMESTAMP,
			last_rows INTEGER,
			last_error TEXT,
			updated_by TEXT,
			updated_at TIMESTAMP,
			owner TEXT,
			owner_until TIMESTAMP
		)`,
	// One row per feedback event on a recommendation. Every read is "this
	// model of this vhost, since", which idx_ml_feedback_model_ts covers.
	QueryInitMLFeedbackTable: `CREATE TABLE IF NOT EXISTS ml_feedback (
			vhost TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			recommendation_id TEXT,
			item_id TEXT,
			outcome TEXT,
			created_at TIMESTAMP NOT NULL
		)`,
	// One row per logged prediction. inputs and outputs are JSON; inputs are
	// masked before they are written. Every read and every purge is "this
	// model of this vhost, by time", which idx_ml_prediction_logs_model_ts
	// covers.
	QueryInitMLPredictionLogsTable: `CREATE TABLE IF NOT EXISTS ml_prediction_logs (
			vhost TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			version TEXT,
			timestamp TIMESTAMP NOT NULL,
			inputs TEXT,
			outputs TEXT,
			latency_ms REAL NOT NULL DEFAULT 0,
			caller_kind TEXT,
			caller_id TEXT
		)`,
	// One row per vhost. spec is the budget as JSON, as ml_models keeps a
	// model, so a new limit is not a schema change.
	QueryInitAIBudgetsTable: `CREATE TABLE IF NOT EXISTS ai_budgets (
			vhost TEXT PRIMARY KEY,
			spec TEXT,
			updated_by TEXT,
			updated_at TIMESTAMP
		)`,
	// One row per hermod-agent installation. devices (the claimed devices'
	// settings) and status (what the agent last reported) are JSON, as
	// ai_budgets keeps a budget, so a new setting is not a schema change.
	// token_hash is the SHA-256 of the agent's token; the token is never kept.
	QueryInitAgentsTable: `CREATE TABLE IF NOT EXISTS agents (
			id TEXT PRIMARY KEY,
			vhost TEXT,
			name TEXT,
			token_hash TEXT,
			devices TEXT,
			status TEXT,
			created_by TEXT,
			created_at TIMESTAMP,
			updated_at TIMESTAMP
		)`,
	// One row per vhost, month and workflow; workflow_id is empty for the
	// vhost's own total. id is storage.AIUsageID. The counters are only ever
	// changed by an UPDATE that adds to them, so replicas sharing the
	// database never lose each other's calls. A *_warned_at column is set once,
	// by whichever replica raises that 80% alert.
	QueryInitAIUsageTable: `CREATE TABLE IF NOT EXISTS ai_usage (
			id TEXT PRIMARY KEY,
			vhost TEXT,
			period TEXT,
			workflow_id TEXT,
			calls BIGINT,
			input_tokens BIGINT,
			output_tokens BIGINT,
			cost_micros BIGINT,
			tokens_warned_at TIMESTAMP,
			cost_warned_at TIMESTAMP,
			updated_at TIMESTAMP
		)`,
	// One row per dead-lettered message, whatever the workflow's dead-letter
	// sink is, so the dead letter page can read every one of them. history is
	// the list of what happened to it, as JSON; status moves from queued to
	// replayed or discarded once, by an UPDATE that requires it still queued.
	QueryInitDeadLettersTable: `CREATE TABLE IF NOT EXISTS dead_letters (
			id TEXT PRIMARY KEY,
			vhost TEXT NOT NULL DEFAULT '',
			workflow_id TEXT NOT NULL,
			message_id TEXT,
			node_id TEXT,
			sink_id TEXT,
			error TEXT,
			failed_at TIMESTAMP NOT NULL,
			payload BLOB,
			payload_size BIGINT NOT NULL DEFAULT 0,
			truncated BOOLEAN DEFAULT FALSE,
			metadata TEXT,
			origin TEXT,
			status TEXT NOT NULL DEFAULT 'queued',
			settled_at TIMESTAMP,
			settled_by TEXT,
			history TEXT,
			record_key TEXT,
			failure_count INTEGER DEFAULT 1,
			first_failed_at TIMESTAMP
		)`,
	// One row per problem: messages failing at one step or sink of one
	// workflow for one cause, counted (storage.WorkflowError). Activity ›
	// Errors reads it; the engine's failure reports write it, merged, a few
	// seconds at a time.
	QueryInitWorkflowErrorsTable: `CREATE TABLE IF NOT EXISTS workflow_errors (
			id TEXT PRIMARY KEY,
			vhost TEXT NOT NULL DEFAULT '',
			workflow_id TEXT NOT NULL,
			node_id TEXT,
			sink_id TEXT,
			kind TEXT,
			cause_key TEXT,
			headline TEXT,
			error TEXT,
			diagnosis TEXT,
			failure_count BIGINT NOT NULL DEFAULT 0,
			first_failed_at TIMESTAMP,
			last_failed_at TIMESTAMP NOT NULL,
			last_message_id TEXT,
			dead_lettered BOOLEAN DEFAULT FALSE,
			traced BOOLEAN DEFAULT FALSE,
			fixed_at TIMESTAMP,
			fixed_by TEXT
		)`,
	QueryInitWorkersTable: `CREATE TABLE IF NOT EXISTS workers (
			id TEXT PRIMARY KEY,
			name TEXT,
			host TEXT,
			port INTEGER,
			description TEXT,
			token TEXT,
			last_seen TIMESTAMP,
			cpu_usage REAL,
			memory_usage REAL,
			cpu_cores INTEGER,
			memory_total_bytes BIGINT,
			memory_used_bytes BIGINT,
			storage_total_bytes BIGINT,
			storage_used_bytes BIGINT,
			created_at TIMESTAMP
		)`,
	QueryInitLogsTable: `CREATE TABLE IF NOT EXISTS logs (
			id TEXT PRIMARY KEY,
			timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			level TEXT,
			message TEXT,
			action TEXT,
			source_id TEXT,
			sink_id TEXT,
			workflow_id TEXT,
			user_id TEXT,
			username TEXT,
			data TEXT
		)`,
	QueryInitWorkflowsTable: `CREATE TABLE IF NOT EXISTS workflows (
            id TEXT PRIMARY KEY,
            name TEXT,
            vhost TEXT,
            active BOOLEAN,
            status TEXT,
            worker_id TEXT,
            owner_id TEXT,
            lease_until TIMESTAMP,
            nodes TEXT,
            edges TEXT,
            dead_letter_sink_id TEXT,
            dead_letters BOOLEAN DEFAULT FALSE,
            dead_letter_key_fields TEXT,
            prioritize_dlq BOOLEAN DEFAULT FALSE,
            max_retries INTEGER DEFAULT 0,
            retry_interval TEXT,
            reconnect_interval TEXT,
            dry_run BOOLEAN DEFAULT FALSE,
            retention_days INTEGER,
            schema_type TEXT,
            schema TEXT,
            cron TEXT,
            idle_timeout TEXT,
            tier TEXT,
            trace_sample_rate REAL,
            dlq_threshold INTEGER DEFAULT 0,
            tags TEXT,
            workspace_id TEXT,
            trace_retention TEXT,
            audit_retention TEXT,
            cpu_request REAL DEFAULT 0,
            memory_request REAL DEFAULT 0,
            throughput_request INTEGER DEFAULT 0,
            total_processed BIGINT DEFAULT 0,
            total_errors BIGINT DEFAULT 0,
            total_lag BIGINT DEFAULT 0,
            created_at TIMESTAMP
        )`,
	QueryInitWorkflowNodeStatesTable: `CREATE TABLE IF NOT EXISTS workflow_node_states (
			workflow_id TEXT,
			node_id TEXT,
			state TEXT,
			PRIMARY KEY (workflow_id, node_id)
		)`,
	QueryInitWebhookRequestsTable: `CREATE TABLE IF NOT EXISTS webhook_requests (
			id TEXT PRIMARY KEY,
			timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			path TEXT,
			method TEXT,
			headers TEXT,
			body BLOB
		)`,
	QueryInitFormSubmissionsTable: `CREATE TABLE IF NOT EXISTS form_submissions (
			id TEXT PRIMARY KEY,
			timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			path TEXT,
			data BLOB,
			status TEXT DEFAULT 'pending'
		)`,
	QueryInitSettingsTable: `CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
	QueryInitAuditLogsTable: `CREATE TABLE IF NOT EXISTS audit_logs (
			id TEXT PRIMARY KEY,
			timestamp TIMESTAMP NOT NULL,
			user_id TEXT NOT NULL,
			username TEXT NOT NULL,
			action TEXT NOT NULL,
			entity_type TEXT NOT NULL,
			entity_id TEXT NOT NULL,
			payload TEXT,
			ip TEXT,
			vhost TEXT
		)`,
	QueryInitSchemasTable: `CREATE TABLE IF NOT EXISTS schemas (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			version INTEGER NOT NULL,
			type TEXT NOT NULL,
			content TEXT NOT NULL,
			created_at TIMESTAMP NOT NULL,
			UNIQUE(name, version)
		)`,
	// No surrogate key and no before_data.
	//
	// The id was a UUID written on every step and selected by nothing — the
	// same write-only column dashboard_history had. before_data held the
	// payload entering a node, which is by definition the after_data of the
	// node before it, so the whole payload chain was stored twice; it is
	// reconstructed on read instead. Measured on PostgreSQL 17 with realistic
	// incompressible payloads, 250k rows: 262 MB -> 123 MB.
	//
	// Rows are never addressed individually — reads are
	// (workflow_id, message_id) and deletes are a timestamp range — so nothing
	// is lost by having no key. See the dashboard_history DDL for the one
	// consequence (PostgreSQL logical replication and replica identity).
	QueryInitMessageTraceStepsTable: `CREATE TABLE IF NOT EXISTS message_trace_steps (
			message_id TEXT NOT NULL,
			workflow_id TEXT NOT NULL,
			node_id TEXT NOT NULL,
			timestamp TIMESTAMP NOT NULL,
			duration_ms INTEGER,
			after_data TEXT,
			after_hash BLOB,
			after_blob BLOB,
			error TEXT,
			wait_data TEXT,
			diagnosis TEXT
		)`,

	// One row per traced message, written alongside the steps.
	//
	// Listing traces used to be
	//   SELECT DISTINCT message_id, MIN(timestamp) ... GROUP BY message_id
	// over the step table, which no index can satisfy: every step the workflow
	// ever produced had to be aggregated before the first 25 rows could be
	// returned. Measured on PostgreSQL 17 at 250k steps that was a sequential
	// scan, ~390 MB of I/O and 58.5 ms, growing linearly with the table. The
	// same page off this table is an index scan at 0.071 ms, and stays there.
	QueryInitMessageTracesTable: `CREATE TABLE IF NOT EXISTS message_traces (
			workflow_id TEXT NOT NULL,
			message_id TEXT NOT NULL,
			started_at TIMESTAMP NOT NULL,
			last_step_at TIMESTAMP NOT NULL,
			duration_ms BIGINT NOT NULL DEFAULT 0,
			step_count INTEGER NOT NULL DEFAULT 0,
			error_count INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (workflow_id, message_id)
		)`,
	QueryInitWorkflowVersionsTable: `CREATE TABLE IF NOT EXISTS workflow_versions (
			id TEXT PRIMARY KEY,
			workflow_id TEXT NOT NULL,
			version INTEGER NOT NULL,
			nodes TEXT,
			edges TEXT,
			config TEXT,
			created_at TIMESTAMP NOT NULL,
			created_by TEXT,
			message TEXT,
			UNIQUE(workflow_id, version)
		)`,
	QueryInitOutboxTable: `CREATE TABLE IF NOT EXISTS outbox (
			id TEXT PRIMARY KEY,
			workflow_id TEXT NOT NULL,
			sink_id TEXT NOT NULL,
			payload BLOB,
			metadata TEXT,
			created_at TIMESTAMP NOT NULL,
			attempts INTEGER DEFAULT 0,
			last_error TEXT,
			status TEXT DEFAULT 'pending'
		)`,
	QueryInitWorkspacesTable: `CREATE TABLE IF NOT EXISTS workspaces (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			description TEXT,
			max_workflows INTEGER DEFAULT 0,
			max_cpu REAL DEFAULT 0,
			max_memory REAL DEFAULT 0,
			max_throughput INTEGER DEFAULT 0,
			created_at TIMESTAMP NOT NULL
		)`,
	QueryInitPluginsTable: `CREATE TABLE IF NOT EXISTS plugins (
            id TEXT PRIMARY KEY,
            name TEXT NOT NULL,
            description TEXT,
            author TEXT,
            stars INTEGER,
            category TEXT,
            certified BOOLEAN,
            type TEXT,
            wasm_url TEXT,
            installed BOOLEAN DEFAULT FALSE,
            installed_at TIMESTAMP,
            created_at TIMESTAMP
        )`,
	QueryInitApprovalsTable: `CREATE TABLE IF NOT EXISTS approvals (
            id TEXT PRIMARY KEY,
            workflow_id TEXT NOT NULL,
            node_id TEXT NOT NULL,
            message_id TEXT NOT NULL,
            payload BLOB,
            metadata TEXT,
            data TEXT,
            form_definition TEXT,
            form_data TEXT,
            status TEXT DEFAULT 'pending',
            created_at TIMESTAMP NOT NULL,
            processed_at TIMESTAMP,
            processed_by TEXT,
            notes TEXT
        )`,
	QueryInitSuspendedMessagesTable: `CREATE TABLE IF NOT EXISTS suspended_messages (
			id TEXT PRIMARY KEY,
			workflow_id TEXT NOT NULL,
			node_id TEXT NOT NULL,
			payload BLOB,
			metadata TEXT,
			data TEXT,
			resume_at TIMESTAMP NOT NULL,
			created_at TIMESTAMP NOT NULL
		)`,
	// One row per sampling interval per vhost. vhost is NOT NULL with a ''
	// default rather than nullable: '' is the global aggregate here, and a
	// NULL would make `WHERE vhost = ''` skip exactly the rows the unfiltered
	// dashboard asks for.
	// Deliberately no surrogate primary key. Rows here are never addressed
	// individually — every read is a range scan over (vhost, timestamp) and
	// every delete is a range sweep — so an id column would be written on
	// every tick and selected by nothing. Measured on a week of samples for
	// one vhost in SQLite, a UUID primary key was 9.6 MB of a 21 MB table:
	// 46% of the disk, for an identifier no query uses.
	//
	// (vhost, timestamp) is not promoted to a primary key in its place: the
	// timestamp is truncated to the second, and nothing guarantees one writer
	// — there is no leader election, so two control-plane nodes sharing a
	// metadata database both sample — so a natural key would turn a duplicate
	// into a failed insert. The one consequence of having no key at all is
	// that PostgreSQL logical replication refuses to publish DELETEs from a
	// table with no replica identity; an operator who adds this table to a
	// publication needs REPLICA IDENTITY FULL, or to leave it out, which is
	// the better answer for a metrics table nobody replicates.
	QueryInitDashboardHistoryTable: `CREATE TABLE IF NOT EXISTS dashboard_history (
			vhost TEXT NOT NULL DEFAULT '',
			timestamp TIMESTAMP NOT NULL,
			throughput REAL NOT NULL DEFAULT 0,
			total_processed BIGINT NOT NULL DEFAULT 0,
			total_errors BIGINT NOT NULL DEFAULT 0,
			total_lag BIGINT NOT NULL DEFAULT 0,
			error_rate REAL NOT NULL DEFAULT 0,
			avg_latency_ms REAL NOT NULL DEFAULT 0,
			active_workflows INTEGER NOT NULL DEFAULT 0,
			active_workers INTEGER NOT NULL DEFAULT 0
		)`,

	QueryUpdateNodeState: "INSERT INTO workflow_node_states (workflow_id, node_id, state) VALUES (?, ?, ?) ON CONFLICT(workflow_id, node_id) DO UPDATE SET state = excluded.state",
	QuerySaveSetting:     "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",

	QueryListSources:        "SELECT id, name, type, vhost, active, status, worker_id, workspace_id, config, sample, state, created_at FROM sources",
	QueryCountSources:       "SELECT COUNT(*) FROM sources",
	QueryCreateSource:       "INSERT INTO sources (id, name, type, vhost, active, status, worker_id, workspace_id, config, sample, state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryUpdateSource:       "UPDATE sources SET name = ?, type = ?, vhost = ?, active = ?, status = ?, worker_id = ?, workspace_id = ?, config = ?, sample = ?, state = ? WHERE id = ?",
	QueryUpdateSourceStatus: "UPDATE sources SET status = ? WHERE id = ?",
	QueryUpdateSourceState:  "UPDATE sources SET state = ? WHERE id = ?",
	QueryUpdateSourceSample: "UPDATE sources SET sample = ? WHERE id = ?",
	QueryDeleteSource:       "DELETE FROM sources WHERE id = ?",
	QueryGetSource:          "SELECT id, name, type, vhost, active, status, worker_id, workspace_id, config, sample, state, created_at FROM sources WHERE id = ?",

	QueryListSinks:        "SELECT id, name, type, vhost, active, status, worker_id, workspace_id, config, created_at FROM sinks",
	QueryCountSinks:       "SELECT COUNT(*) FROM sinks",
	QueryCreateSink:       "INSERT INTO sinks (id, name, type, vhost, active, status, worker_id, workspace_id, config, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryUpdateSink:       "UPDATE sinks SET name = ?, type = ?, vhost = ?, active = ?, status = ?, worker_id = ?, workspace_id = ?, config = ? WHERE id = ?",
	QueryUpdateSinkStatus: "UPDATE sinks SET status = ? WHERE id = ?",
	QueryDeleteSink:       "DELETE FROM sinks WHERE id = ?",
	QueryGetSink:          "SELECT id, name, type, vhost, active, status, worker_id, workspace_id, config, created_at FROM sinks WHERE id = ?",

	QueryListUsers:            "SELECT id, username, full_name, email, role, vhosts, two_factor_enabled, created_at FROM users",
	QueryCountUsers:           "SELECT COUNT(*) FROM users",
	QueryCreateUser:           "INSERT INTO users (id, username, password, full_name, email, role, vhosts, two_factor_enabled, two_factor_secret, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryUpdateUser:           "UPDATE users SET username = ?, password = ?, full_name = ?, email = ?, role = ?, vhosts = ?, two_factor_enabled = ?, two_factor_secret = ? WHERE id = ?",
	QueryUpdateUserNoPassword: "UPDATE users SET username = ?, full_name = ?, email = ?, role = ?, vhosts = ?, two_factor_enabled = ?, two_factor_secret = ? WHERE id = ?",
	QueryDeleteUser:           "DELETE FROM users WHERE id = ?",
	QueryGetUser:              "SELECT id, username, password, full_name, email, role, vhosts, two_factor_enabled, two_factor_secret, created_at FROM users WHERE id = ?",
	QueryGetUserByUsername:    "SELECT id, username, password, full_name, email, role, vhosts, two_factor_enabled, two_factor_secret, created_at FROM users WHERE username = ?",
	QueryGetUserByEmail:       "SELECT id, username, password, full_name, email, role, vhosts, two_factor_enabled, two_factor_secret, created_at FROM users WHERE email = ?",

	QueryListVHosts:  "SELECT id, name, description, created_at FROM vhosts",
	QueryCountVHosts: "SELECT COUNT(*) FROM vhosts",
	QueryCreateVHost: "INSERT INTO vhosts (id, name, description, created_at) VALUES (?, ?, ?, ?)",
	QueryUpdateVHost: "UPDATE vhosts SET name = ?, description = ? WHERE id = ?",
	QueryDeleteVHost: "DELETE FROM vhosts WHERE id = ?",

	QueryListVHostSecrets:   "SELECT name, updated_by, created_at, updated_at FROM vhost_secrets WHERE vhost = ? ORDER BY name",
	QueryGetVHostSecret:     "SELECT value, updated_by, created_at, updated_at FROM vhost_secrets WHERE id = ?",
	QueryInsertVHostSecret:  "INSERT INTO vhost_secrets (id, vhost, name, value, updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
	QueryUpdateVHostSecret:  "UPDATE vhost_secrets SET value = ?, updated_by = ?, updated_at = ? WHERE id = ?",
	QueryDeleteVHostSecret:  "DELETE FROM vhost_secrets WHERE id = ?",
	QueryDeleteVHostSecrets: "DELETE FROM vhost_secrets WHERE vhost = ?",

	QueryListMLModels:            "SELECT name, spec, serving_key_hash, updated_by, created_at, updated_at, retrain, retrain_status, scoring FROM ml_models WHERE vhost = ? ORDER BY name",
	QueryGetMLModel:              "SELECT spec, serving_key_hash, updated_by, created_at, updated_at, retrain, retrain_status, scoring FROM ml_models WHERE id = ?",
	QueryInsertMLModel:           "INSERT INTO ml_models (id, vhost, name, spec, serving_key_hash, updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
	QueryUpdateMLModel:           "UPDATE ml_models SET spec = ?, updated_by = ?, updated_at = ? WHERE id = ?",
	QuerySetMLModelServingKey:    "UPDATE ml_models SET serving_key_hash = ? WHERE id = ?",
	QueryDeleteMLModel:           "DELETE FROM ml_models WHERE id = ?",
	QueryDeleteMLModelsOfVHost:   "DELETE FROM ml_models WHERE vhost = ?",
	QueryListRetrainingMLModels:  "SELECT vhost, name, spec, serving_key_hash, updated_by, created_at, updated_at, retrain, retrain_status, scoring FROM ml_models WHERE retrain IS NOT NULL ORDER BY id",
	QuerySetMLModelRetrain:       "UPDATE ml_models SET retrain = ? WHERE id = ?",
	QuerySetMLModelRetrainStatus: "UPDATE ml_models SET retrain_status = ? WHERE id = ?",
	QuerySetMLModelScoring:       "UPDATE ml_models SET scoring = ? WHERE id = ?",
	// The workflow lease's compare-and-set (QueryAcquireLease), on the model:
	// it takes an unclaimed or expired claim, or renews the owner's own.
	QueryClaimMLModelTraining:   "UPDATE ml_models SET training_owner = ?, training_until = ? WHERE id = ? AND (training_owner IS NULL OR training_until IS NULL OR training_until < ? OR training_owner = ?)",
	QueryReleaseMLModelTraining: "UPDATE ml_models SET training_owner = NULL, training_until = NULL WHERE id = ? AND training_owner = ?",

	QueryListMLScripts:          "SELECT name, version, sha256, description, created_by, created_at FROM ml_scripts WHERE vhost = ? ORDER BY name, version DESC",
	QueryListMLScriptVersions:   "SELECT version, sha256, description, created_by, created_at FROM ml_scripts WHERE vhost = ? AND name = ? ORDER BY version DESC",
	QueryGetLatestMLScript:      "SELECT version, sha256, source, description, created_by, created_at FROM ml_scripts WHERE vhost = ? AND name = ? AND version = (SELECT MAX(version) FROM ml_scripts WHERE vhost = ? AND name = ?)",
	QueryInsertMLScript:         "INSERT INTO ml_scripts (id, vhost, name, version, sha256, source, description, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryDeleteMLScript:         "DELETE FROM ml_scripts WHERE vhost = ? AND name = ?",
	QueryDeleteMLScriptsOfVHost: "DELETE FROM ml_scripts WHERE vhost = ?",

	QueryInsertMLBlobChunk: "INSERT INTO ml_blobs (id, vhost, blob_key, chunk, chunks, size, data, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
	QueryDeleteMLBlob:      "DELETE FROM ml_blobs WHERE vhost = ? AND blob_key = ?",
	QueryCountMLBlob:       "SELECT COUNT(*) FROM ml_blobs WHERE vhost = ? AND blob_key = ? AND chunk = 0",
	QueryGetMLBlob:         "SELECT chunk, chunks, data FROM ml_blobs WHERE vhost = ? AND blob_key = ? ORDER BY chunk",
	QueryListMLBlobs:       "SELECT blob_key, size, updated_at FROM ml_blobs WHERE vhost = ? AND chunk = 0 AND blob_key LIKE ? ESCAPE '!'",
	QueryListMLBlobsData:   "SELECT blob_key, chunk, chunks, size, updated_at, data FROM ml_blobs WHERE vhost = ? AND blob_key LIKE ? ESCAPE '!' ORDER BY blob_key, chunk",
	QueryCountMLBlobs:      "SELECT COUNT(*) FROM ml_blobs WHERE vhost = ? AND chunk = 0 AND blob_key LIKE ? ESCAPE '!'",
	QueryDeleteMLBlobs:     "DELETE FROM ml_blobs WHERE vhost = ? AND blob_key LIKE ? ESCAPE '!'",

	// A job is claimable when it is queued, or running under a claim that
	// expired: the Hermod running it stopped. The candidates are read first and
	// each is then claimed with the same condition, so of two Hermods racing
	// for one job exactly one update lands.
	QueryInsertMLJob:          "INSERT INTO ml_jobs (id, vhost, model, kind, status, progress, progress_message, request, result, result_ref, error, callback_url, callback_status, callback_attempts, callback_next_at, callback_error, caller_kind, created_by, cancel_requested, attempts, claimed_by, claim_until, created_at, started_at, finished_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryGetMLJob:             "SELECT id, vhost, model, kind, status, progress, progress_message, request, result, result_ref, error, callback_url, callback_status, callback_attempts, callback_next_at, callback_error, caller_kind, created_by, cancel_requested, attempts, claimed_by, claim_until, created_at, started_at, finished_at, expires_at FROM ml_jobs WHERE vhost = ? AND id = ?",
	QueryListMLJobs:           "SELECT id, vhost, model, kind, status, progress, progress_message, NULL, NULL, result_ref, error, callback_url, callback_status, callback_attempts, callback_next_at, callback_error, caller_kind, created_by, cancel_requested, attempts, claimed_by, claim_until, created_at, started_at, finished_at, expires_at FROM ml_jobs WHERE vhost = ? AND (? = '' OR model = ?) AND (? = '' OR status = ?) ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?",
	QueryCountMLJobs:          "SELECT COUNT(*) FROM ml_jobs WHERE vhost = ? AND (? = '' OR model = ?) AND (? = '' OR status = ?)",
	QueryMLJobClaimCandidates: "SELECT id FROM ml_jobs WHERE (status = 'queued' OR (status = 'running' AND (claim_until IS NULL OR claim_until < ?))) ORDER BY created_at, id LIMIT 10",
	QueryClaimMLJob:           "UPDATE ml_jobs SET status = 'running', claimed_by = ?, claim_until = ?, started_at = COALESCE(started_at, ?), attempts = attempts + 1 WHERE id = ? AND (status = 'queued' OR (status = 'running' AND (claim_until IS NULL OR claim_until < ?)))",
	QueryUpdateMLJobProgress:  "UPDATE ml_jobs SET progress = ?, progress_message = ?, claim_until = ? WHERE id = ? AND claimed_by = ? AND status = 'running'",
	QueryMLJobCancelRequested: "SELECT cancel_requested FROM ml_jobs WHERE id = ?",
	QueryGetMLJobVHost:        "SELECT vhost FROM ml_jobs WHERE id = ?",
	QueryGetMLJobCallbackURL:  "SELECT callback_url FROM ml_jobs WHERE id = ?",
	// progress is 1 for every finished job, whatever its end: there is nothing
	// left to do.
	QueryFinishMLJob:             "UPDATE ml_jobs SET status = ?, progress = 1, result = ?, result_ref = ?, error = ?, finished_at = ?, callback_status = ?, callback_next_at = ?, claimed_by = NULL, claim_until = NULL WHERE id = ? AND claimed_by = ? AND status = 'running'",
	QueryCancelQueuedMLJob:       "UPDATE ml_jobs SET status = 'cancelled', progress = 1, finished_at = ?, callback_status = CASE WHEN callback_url IS NULL OR callback_url = '' THEN NULL ELSE 'pending' END, callback_next_at = ? WHERE vhost = ? AND id = ? AND status = 'queued'",
	QueryRequestMLJobCancel:      "UPDATE ml_jobs SET cancel_requested = ? WHERE vhost = ? AND id = ? AND status = 'running'",
	QueryMLJobCallbackCandidates: "SELECT id FROM ml_jobs WHERE callback_status = 'pending' AND callback_next_at <= ? AND (claimed_by IS NULL OR claim_until IS NULL OR claim_until < ?) ORDER BY callback_next_at, id LIMIT 10",
	QueryClaimMLJobCallback:      "UPDATE ml_jobs SET claimed_by = ?, claim_until = ? WHERE id = ? AND callback_status = 'pending' AND callback_next_at <= ? AND (claimed_by IS NULL OR claim_until IS NULL OR claim_until < ?)",
	QueryRecordMLJobCallback:     "UPDATE ml_jobs SET callback_status = ?, callback_attempts = ?, callback_next_at = ?, callback_error = ?, claimed_by = NULL, claim_until = NULL WHERE id = ? AND claimed_by = ?",
	QueryInsertMLJobResult:       "INSERT INTO ml_job_results (job_id, vhost, result, expires_at) SELECT id, vhost, ?, expires_at FROM ml_jobs WHERE vhost = ? AND id = ?",
	QueryGetMLJobResult:          "SELECT result FROM ml_job_results WHERE vhost = ? AND job_id = ?",
	QueryDeleteMLJobResult:       "DELETE FROM ml_job_results WHERE vhost = ? AND job_id = ?",
	QueryDeleteExpiredMLJobs:     "DELETE FROM ml_jobs WHERE expires_at < ?",
	QueryDeleteExpiredMLResults:  "DELETE FROM ml_job_results WHERE expires_at < ?",
	QueryDeleteMLJobsOfVHost:     "DELETE FROM ml_jobs WHERE vhost = ?",
	QueryDeleteMLResultsOfVHost:  "DELETE FROM ml_job_results WHERE vhost = ?",

	QueryGetMLQuotas:    "SELECT spec, updated_by, updated_at FROM ml_quotas WHERE vhost = ?",
	QueryInsertMLQuotas: "INSERT INTO ml_quotas (vhost, spec, updated_by, updated_at) VALUES (?, ?, ?, ?)",
	QueryUpdateMLQuotas: "UPDATE ml_quotas SET spec = ?, updated_by = ?, updated_at = ? WHERE vhost = ?",
	QueryDeleteMLQuotas: "DELETE FROM ml_quotas WHERE vhost = ?",

	QueryListMLSchedules:          "SELECT vhost, kind, name, schedule, spec, last_run, last_rows, last_error, updated_by, updated_at FROM ml_schedules ORDER BY id",
	QueryGetMLSchedule:            "SELECT vhost, kind, name, schedule, spec, last_run, last_rows, last_error, updated_by, updated_at FROM ml_schedules WHERE id = ?",
	QueryInsertMLSchedule:         "INSERT INTO ml_schedules (id, vhost, kind, name, schedule, spec, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
	QueryUpdateMLSchedule:         "UPDATE ml_schedules SET schedule = ?, spec = ?, updated_by = ?, updated_at = ? WHERE id = ?",
	QueryDeleteMLSchedule:         "DELETE FROM ml_schedules WHERE id = ?",
	QuerySetMLScheduleRun:         "UPDATE ml_schedules SET last_run = ?, last_rows = ?, last_error = ? WHERE id = ?",
	QueryClaimMLSchedule:          "UPDATE ml_schedules SET owner = ?, owner_until = ? WHERE id = ? AND (owner IS NULL OR owner_until IS NULL OR owner_until < ? OR owner = ?)",
	QueryReleaseMLSchedule:        "UPDATE ml_schedules SET owner = NULL, owner_until = NULL WHERE id = ? AND owner = ?",
	QueryDeleteMLSchedulesOfVHost: "DELETE FROM ml_schedules WHERE vhost = ?",
	QueryInsertMLFeedback:         "INSERT INTO ml_feedback (vhost, model, recommendation_id, item_id, outcome, created_at) VALUES (?, ?, ?, ?, ?, ?)",
	QueryCountMLFeedback:          "SELECT outcome, COUNT(*) FROM ml_feedback WHERE vhost = ? AND model = ? AND created_at >= ? GROUP BY outcome",
	QueryDeleteMLFeedbackOfModel:  "DELETE FROM ml_feedback WHERE vhost = ? AND model = ?",
	QueryDeleteMLFeedbackOfVHost:  "DELETE FROM ml_feedback WHERE vhost = ?",

	QueryGetAIBudget:             "SELECT spec, updated_by, updated_at FROM ai_budgets WHERE vhost = ?",
	QueryInsertAIBudget:          "INSERT INTO ai_budgets (vhost, spec, updated_by, updated_at) VALUES (?, ?, ?, ?)",
	QueryUpdateAIBudget:          "UPDATE ai_budgets SET spec = ?, updated_by = ?, updated_at = ? WHERE vhost = ?",
	QueryDeleteAIBudget:          "DELETE FROM ai_budgets WHERE vhost = ?",
	QueryInsertAgent:             "INSERT INTO agents (id, vhost, name, token_hash, devices, status, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryGetAgent:                "SELECT id, vhost, name, token_hash, devices, status, created_by, created_at, updated_at FROM agents WHERE id = ?",
	QueryListAgents:              "SELECT id, vhost, name, token_hash, devices, status, created_by, created_at, updated_at FROM agents WHERE vhost = ? ORDER BY name, id",
	QueryListAllAgents:           "SELECT id, vhost, name, token_hash, devices, status, created_by, created_at, updated_at FROM agents ORDER BY vhost, name, id",
	QueryUpdateAgentDevices:      "UPDATE agents SET name = ?, devices = ?, updated_at = ? WHERE id = ?",
	QueryUpdateAgentStatus:       "UPDATE agents SET status = ? WHERE id = ?",
	QueryUpdateAgentToken:        "UPDATE agents SET token_hash = ?, updated_at = ? WHERE id = ?",
	QueryDeleteAgent:             "DELETE FROM agents WHERE id = ?",
	QueryDeleteAgentsOfVHost:     "DELETE FROM agents WHERE vhost = ?",
	QueryAddAIUsage:              "UPDATE ai_usage SET calls = calls + 1, input_tokens = input_tokens + ?, output_tokens = output_tokens + ?, cost_micros = cost_micros + ?, updated_at = ? WHERE id = ?",
	QueryInsertAIUsage:           "INSERT INTO ai_usage (id, vhost, period, workflow_id, calls, input_tokens, output_tokens, cost_micros, updated_at) VALUES (?, ?, ?, ?, 1, ?, ?, ?, ?)",
	QueryGetAIUsage:              "SELECT calls, input_tokens, output_tokens, cost_micros, tokens_warned_at, cost_warned_at, updated_at FROM ai_usage WHERE id = ?",
	QueryListAIUsage:             "SELECT workflow_id, calls, input_tokens, output_tokens, cost_micros, tokens_warned_at, cost_warned_at, updated_at FROM ai_usage WHERE vhost = ? AND period = ? ORDER BY workflow_id",
	QueryMarkAIUsageTokensWarned: "UPDATE ai_usage SET tokens_warned_at = ? WHERE id = ? AND tokens_warned_at IS NULL",
	QueryMarkAIUsageCostWarned:   "UPDATE ai_usage SET cost_warned_at = ? WHERE id = ? AND cost_warned_at IS NULL",
	QueryDeleteAIUsageOfVHost:    "DELETE FROM ai_usage WHERE vhost = ?",

	QueryInsertWorkflowError:   "INSERT INTO workflow_errors (id, vhost, workflow_id, node_id, sink_id, kind, cause_key, headline, error, diagnosis, failure_count, first_failed_at, last_failed_at, last_message_id, dead_lettered, traced, fixed_at, fixed_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryUpdateWorkflowError:   "UPDATE workflow_errors SET headline = ?, error = ?, diagnosis = ?, failure_count = ?, first_failed_at = ?, last_failed_at = ?, last_message_id = ?, dead_lettered = ?, traced = ?, fixed_at = ?, fixed_by = ? WHERE id = ?",
	QuerySelectWorkflowErrors:  "SELECT id, vhost, workflow_id, node_id, sink_id, kind, cause_key, headline, error, diagnosis, failure_count, first_failed_at, last_failed_at, last_message_id, dead_lettered, traced, fixed_at, fixed_by FROM workflow_errors",
	QueryFixWorkflowError:      "UPDATE workflow_errors SET fixed_at = ?, fixed_by = ? WHERE id = ?",
	QueryPurgeWorkflowErrors:   "DELETE FROM workflow_errors WHERE last_failed_at < ?",
	QueryInsertDeadLetter:      "INSERT INTO dead_letters (id, vhost, workflow_id, message_id, node_id, sink_id, error, failed_at, payload, payload_size, truncated, metadata, origin, status, settled_at, settled_by, history, record_key, failure_count, first_failed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryGetDeadLetter:         "SELECT id, vhost, workflow_id, message_id, node_id, sink_id, error, failed_at, payload, payload_size, truncated, metadata, origin, status, settled_at, settled_by, history, record_key, failure_count, first_failed_at FROM dead_letters WHERE id = ?",
	QueryFindDeadLetterGroup:   "SELECT id, vhost, workflow_id, message_id, node_id, sink_id, error, failed_at, payload, payload_size, truncated, metadata, origin, status, settled_at, settled_by, history, record_key, failure_count, first_failed_at FROM dead_letters WHERE workflow_id = ? AND COALESCE(node_id, '') = ? AND COALESCE(sink_id, '') = ? AND record_key = ? AND status = 'queued' ORDER BY failed_at DESC, id DESC",
	QueryUpdateDeadLetter:      "UPDATE dead_letters SET message_id = ?, error = ?, failed_at = ?, payload = ?, payload_size = ?, truncated = ?, metadata = ?, origin = ?, history = ?, record_key = ?, failure_count = ?, first_failed_at = ? WHERE id = ? AND status = 'queued' AND (CASE WHEN failure_count > 1 THEN failure_count ELSE 1 END) = ?",
	QuerySumDeadLetterAttempts: "SELECT COALESCE(SUM(CASE WHEN failure_count > 1 THEN failure_count ELSE 1 END), 0) FROM dead_letters",
	QueryListDeadLetters:       "SELECT id, vhost, workflow_id, message_id, node_id, sink_id, error, failed_at, payload_size, truncated, status, settled_at, settled_by, record_key, failure_count, first_failed_at FROM dead_letters",
	QueryCountDeadLetters:      "SELECT COUNT(*) FROM dead_letters",
	QuerySettleDeadLetter:      "UPDATE dead_letters SET status = ?, settled_at = ?, settled_by = ?, history = ? WHERE id = ? AND status = 'queued'",
	QueryDeadLetterTopError:    "SELECT error, COUNT(*) FROM dead_letters%s GROUP BY error ORDER BY COUNT(*) DESC, error LIMIT 1",
	QueryPurgeDeadLetters:      "DELETE FROM dead_letters WHERE failed_at < ? AND status <> 'queued'",
	QuerySetDeadLetterHistory:  "UPDATE dead_letters SET history = ? WHERE id = ? AND status = ?",
	QueryGetVHost:              "SELECT id, name, description, created_at FROM vhosts WHERE id = ?",

	QueryInsertMLPredictionLog:         "INSERT INTO ml_prediction_logs (vhost, model, version, timestamp, inputs, outputs, latency_ms, caller_kind, caller_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryListMLPredictionLogs:          "SELECT version, timestamp, inputs, outputs, latency_ms, caller_kind, caller_id FROM ml_prediction_logs WHERE vhost = ? AND model = ? ORDER BY timestamp DESC LIMIT ?",
	QueryPurgeMLPredictionLogsOfModel:  "DELETE FROM ml_prediction_logs WHERE vhost = ? AND model = ? AND timestamp < ?",
	QueryPurgeMLPredictionLogsOfVHost:  "DELETE FROM ml_prediction_logs WHERE vhost = ? AND timestamp < ?",
	QueryPurgeMLPredictionLogs:         "DELETE FROM ml_prediction_logs WHERE timestamp < ?",
	QueryDeleteMLPredictionLogsOfModel: "DELETE FROM ml_prediction_logs WHERE vhost = ? AND model = ?",
	QueryDeleteMLPredictionLogsOfVHost: "DELETE FROM ml_prediction_logs WHERE vhost = ?",

	QueryListWorkflows:        "SELECT id, name, vhost, active, status, worker_id, owner_id, lease_until, nodes, edges, dead_letter_sink_id, dead_letters, dead_letter_key_fields, prioritize_dlq, max_retries, retry_interval, reconnect_interval, dry_run, schema_type, schema, retention_days, cron, idle_timeout, tier, trace_sample_rate, dlq_threshold, tags, workspace_id, trace_retention, audit_retention, cpu_request, memory_request, throughput_request, total_processed, total_errors, total_lag, created_at FROM workflows",
	QueryCountWorkflows:       "SELECT COUNT(*) FROM workflows",
	QueryCreateWorkflow:       "INSERT INTO workflows (id, name, vhost, active, status, worker_id, nodes, edges, dead_letter_sink_id, dead_letters, dead_letter_key_fields, prioritize_dlq, max_retries, retry_interval, reconnect_interval, dry_run, schema_type, schema, retention_days, cron, idle_timeout, tier, trace_sample_rate, dlq_threshold, tags, workspace_id, trace_retention, audit_retention, cpu_request, memory_request, throughput_request, total_processed, total_errors, total_lag, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryUpdateWorkflow:       "UPDATE workflows SET name = ?, vhost = ?, active = ?, status = ?, worker_id = ?, nodes = ?, edges = ?, dead_letter_sink_id = ?, dead_letters = ?, dead_letter_key_fields = ?, prioritize_dlq = ?, max_retries = ?, retry_interval = ?, reconnect_interval = ?, dry_run = ?, schema_type = ?, schema = ?, retention_days = ?, cron = ?, idle_timeout = ?, tier = ?, trace_sample_rate = ?, dlq_threshold = ?, tags = ?, workspace_id = ?, trace_retention = ?, audit_retention = ?, cpu_request = ?, memory_request = ?, throughput_request = ?, total_processed = ?, total_errors = ?, total_lag = ? WHERE id = ?",
	QueryUpdateWorkflowStatus: "UPDATE workflows SET status = ? WHERE id = ?",
	QueryUpdateWorkflowStats:  "UPDATE workflows SET total_processed = ?, total_errors = ?, total_lag = ? WHERE id = ?",
	QueryDeleteWorkflow:       "DELETE FROM workflows WHERE id = ?",
	QueryGetWorkflow:          "SELECT id, name, vhost, active, status, worker_id, owner_id, lease_until, nodes, edges, dead_letter_sink_id, dead_letters, dead_letter_key_fields, prioritize_dlq, max_retries, retry_interval, reconnect_interval, dry_run, schema_type, schema, retention_days, cron, idle_timeout, tier, trace_sample_rate, dlq_threshold, tags, workspace_id, trace_retention, audit_retention, cpu_request, memory_request, throughput_request, total_processed, total_errors, total_lag, created_at FROM workflows WHERE id = ?",
	QueryAcquireLease:         "UPDATE workflows SET owner_id = ?, lease_until = ? WHERE id = ? AND (owner_id IS NULL OR lease_until IS NULL OR lease_until < ? OR owner_id = ?)",
	QueryRenewLease:           "UPDATE workflows SET lease_until = ? WHERE id = ? AND owner_id = ? AND lease_until IS NOT NULL AND lease_until >= ?",
	QueryReleaseLease:         "UPDATE workflows SET owner_id = NULL, lease_until = NULL WHERE id = ? AND owner_id = ?",

	QueryListWorkspaces:  "SELECT id, name, description, max_workflows, max_cpu, max_memory, max_throughput, created_at FROM workspaces ORDER BY name ASC",
	QueryCreateWorkspace: "INSERT INTO workspaces (id, name, description, max_workflows, max_cpu, max_memory, max_throughput, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
	QueryUpdateWorkspace: "UPDATE workspaces SET name = ?, description = ?, max_workflows = ?, max_cpu = ?, max_memory = ?, max_throughput = ? WHERE id = ?",
	QueryDeleteWorkspace: "DELETE FROM workspaces WHERE id = ?",

	QueryClearWorkflowWorkspace: "UPDATE workflows SET workspace_id = '' WHERE workspace_id = ?",
	QueryClearSourceWorkspace:   "UPDATE sources SET workspace_id = '' WHERE workspace_id = ?",
	QueryClearSinkWorkspace:     "UPDATE sinks SET workspace_id = '' WHERE workspace_id = ?",
	QueryGetWorkspace:           "SELECT id, name, description, max_workflows, max_cpu, max_memory, max_throughput, created_at FROM workspaces WHERE id = ?",

	QueryListWorkers:     "SELECT id, name, host, port, description, token, last_seen, " + workerResourceColumns + ", created_at FROM workers",
	QueryCountWorkers:    "SELECT COUNT(*) FROM workers",
	QueryCreateWorker:    "INSERT INTO workers (id, name, host, port, description, token, last_seen, " + workerResourceColumns + ", created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryUpdateWorker:    "UPDATE workers SET name = ?, host = ?, port = ?, description = ?, token = ?, last_seen = ?, cpu_usage = ?, memory_usage = ?, cpu_cores = ?, memory_total_bytes = ?, memory_used_bytes = ?, storage_total_bytes = ?, storage_used_bytes = ? WHERE id = ?",
	QueryUpdateHeartbeat: "UPDATE workers SET last_seen = ?, cpu_usage = ?, memory_usage = ?, cpu_cores = ?, memory_total_bytes = ?, memory_used_bytes = ?, storage_total_bytes = ?, storage_used_bytes = ? WHERE id = ?",
	QueryDeleteWorker:    "DELETE FROM workers WHERE id = ?",
	QueryGetWorker:       "SELECT id, name, host, port, description, token, last_seen, " + workerResourceColumns + ", created_at FROM workers WHERE id = ?",

	QueryListLogs:   "SELECT id, timestamp, level, message, action, source_id, sink_id, workflow_id, user_id, username, data FROM logs",
	QueryCountLogs:  "SELECT COUNT(*) FROM logs",
	QueryCreateLog:  "INSERT INTO logs (id, timestamp, level, message, action, source_id, sink_id, workflow_id, user_id, username, data) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryDeleteLogs: "DELETE FROM logs",

	QueryGetSetting: "SELECT value FROM settings WHERE key = ?",

	QueryCreateAuditLog: "INSERT INTO audit_logs (id, timestamp, user_id, username, action, entity_type, entity_id, payload, ip, vhost) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryListAuditLogs:  "SELECT id, timestamp, user_id, username, action, entity_type, entity_id, payload, ip, vhost FROM audit_logs",
	QueryCountAuditLogs: "SELECT COUNT(*) FROM audit_logs",
	QueryPurgeAuditLogs: "DELETE FROM audit_logs WHERE timestamp < ?",
	// Scoped to one workflow, always. The unscoped form this replaces was
	// called from inside a loop over workflows, each passing its own cutoff, so
	// the shortest window in the deployment decided what every workflow kept.
	//
	// workflow_id leads idx_trace_wf_ts, so this is a range scan over one
	// workflow's rows rather than the sequential scan of the whole table that
	// the unscoped delete had to do once per workflow per hour.
	QueryPurgeWorkflowTraceSteps:   "DELETE FROM message_trace_steps WHERE workflow_id = ? AND timestamp < ?",
	QueryPurgeWorkflowTraceParents: "DELETE FROM message_traces WHERE workflow_id = ? AND started_at < ?",

	// Everything for one workflow, regardless of age: what a deleted workflow
	// leaves behind, which nothing else ever reclaims.
	QueryDeleteWorkflowTraceSteps:   "DELETE FROM message_trace_steps WHERE workflow_id = ?",
	QueryDeleteWorkflowTraceParents: "DELETE FROM message_traces WHERE workflow_id = ?",

	// Which workflows still have traces here. Read from the parent table rather
	// than from the steps: it holds one row per message instead of one per node
	// per message, and (workflow_id, message_id) is its primary key, so the
	// distinct scan is over the smaller of the two by roughly the step count.
	QueryDistinctTraceWorkflows: "SELECT DISTINCT workflow_id FROM message_traces",

	QueryCreateWebhookRequest:  "INSERT INTO webhook_requests (id, timestamp, path, method, headers, body) VALUES (?, ?, ?, ?, ?, ?)",
	QueryListWebhookRequests:   "SELECT id, timestamp, path, method, headers, body FROM webhook_requests",
	QueryCountWebhookRequests:  "SELECT COUNT(*) FROM webhook_requests",
	QueryGetWebhookRequest:     "SELECT id, timestamp, path, method, headers, body FROM webhook_requests WHERE id = ?",
	QueryDeleteWebhookRequests: "DELETE FROM webhook_requests",

	QueryCreateFormSubmission:       "INSERT INTO form_submissions (id, timestamp, path, data, status) VALUES (?, ?, ?, ?, ?)",
	QueryListFormSubmissions:        "SELECT id, timestamp, path, data, status FROM form_submissions",
	QueryCountFormSubmissions:       "SELECT COUNT(*) FROM form_submissions",
	QueryGetFormSubmission:          "SELECT id, timestamp, path, data, status FROM form_submissions WHERE id = ?",
	QueryUpdateFormSubmissionStatus: "UPDATE form_submissions SET status = ? WHERE id = ?",
	QueryDeleteFormSubmissions:      "DELETE FROM form_submissions",

	QueryListSchemas:     "SELECT id, name, version, type, content, created_at FROM schemas WHERE name = ? ORDER BY version DESC",
	QueryListAllSchemas:  "SELECT id, name, version, type, content, created_at FROM schemas WHERE (name, version) IN (SELECT name, MAX(version) FROM schemas GROUP BY name) ORDER BY name ASC",
	QueryGetSchema:       "SELECT id, name, version, type, content, created_at FROM schemas WHERE name = ? AND version = ?",
	QueryGetLatestSchema: "SELECT id, name, version, type, content, created_at FROM schemas WHERE name = ? ORDER BY version DESC LIMIT 1",
	QueryCreateSchema:    "INSERT INTO schemas (id, name, version, type, content, created_at) VALUES (?, ?, ?, ?, ?, ?)",

	QueryRecordTraceStep: "INSERT INTO message_trace_steps (message_id, workflow_id, node_id, timestamp, duration_ms, after_hash, after_blob, error, wait_data, diagnosis) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	// Used only where the id column survives because the database predates the
	// narrowing and could not be altered (SQLite cannot drop a primary key).
	// It is NOT NULL there, so omitting it would fail every trace write.
	QueryRecordTraceStepLegacyID: "INSERT INTO message_trace_steps (id, message_id, workflow_id, node_id, timestamp, duration_ms, after_hash, after_blob, error, wait_data, diagnosis) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",

	QueryUpsertMessageTrace: "INSERT INTO message_traces (workflow_id, message_id, started_at, last_step_at, duration_ms, step_count, error_count) VALUES (?, ?, ?, ?, ?, 1, ?) ON CONFLICT(workflow_id, message_id) DO UPDATE SET last_step_at = excluded.last_step_at, duration_ms = message_traces.duration_ms + excluded.duration_ms, step_count = message_traces.step_count + 1, error_count = message_traces.error_count + excluded.error_count",

	// Newest-first with a keyset cursor; the caller passes the CreatedAt of the
	// last row it saw, so page 200 costs what page 1 does.
	QueryListMessageTracesKeyset: "SELECT message_id, started_at, duration_ms, step_count, error_count FROM message_traces WHERE workflow_id = ? AND started_at < ? ORDER BY started_at DESC LIMIT ?",
	QueryListMessageTracesOffset: "SELECT message_id, started_at, duration_ms, step_count, error_count FROM message_traces WHERE workflow_id = ? ORDER BY started_at DESC LIMIT ? OFFSET ?",

	QueryPurgeMessageTraceParents: "DELETE FROM message_traces WHERE started_at < ?",
	QueryGetMessageTrace:          "SELECT node_id, timestamp, duration_ms, after_data, after_hash, after_blob, error, wait_data, diagnosis FROM message_trace_steps WHERE workflow_id = ? AND message_id = ? ORDER BY timestamp ASC",

	QueryCreateWorkflowVersion: "INSERT INTO workflow_versions (id, workflow_id, version, nodes, edges, config, created_at, created_by, message) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryListWorkflowVersions:  "SELECT id, workflow_id, version, created_at, created_by, message FROM workflow_versions WHERE workflow_id = ? ORDER BY version DESC",
	QueryGetWorkflowVersion:    "SELECT id, workflow_id, version, nodes, edges, config, created_at, created_by, message FROM workflow_versions WHERE workflow_id = ? AND version = ?",

	QueryCreateOutboxItem: "INSERT INTO outbox (id, workflow_id, sink_id, payload, metadata, created_at, attempts, last_error, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryListOutboxItems:  "SELECT id, workflow_id, sink_id, payload, metadata, created_at, attempts, last_error, status FROM outbox WHERE status = ? ORDER BY created_at ASC LIMIT ?",
	QueryDeleteOutboxItem: "DELETE FROM outbox WHERE id = ?",
	QueryUpdateOutboxItem: "UPDATE outbox SET attempts = ?, last_error = ?, status = ? WHERE id = ?",
	QueryListPlugins:      "SELECT id, name, description, author, stars, category, certified, type, wasm_url, installed, installed_at, created_at FROM plugins ORDER BY created_at DESC, id DESC",
	QueryGetPlugin:        "SELECT id, name, description, author, stars, category, certified, type, wasm_url, installed, installed_at, created_at FROM plugins WHERE id = ?",
	QueryCreatePlugin:     "INSERT INTO plugins (id, name, description, author, stars, category, certified, type, wasm_url, installed, installed_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryUpdatePlugin:     "UPDATE plugins SET name = ?, description = ?, author = ?, stars = ?, category = ?, certified = ?, type = ?, wasm_url = ?, installed = ?, installed_at = ? WHERE id = ?",
	QueryInstallPlugin:    "UPDATE plugins SET installed = TRUE, installed_at = ? WHERE id = ?",
	QueryUninstallPlugin:  "UPDATE plugins SET installed = FALSE, installed_at = NULL WHERE id = ?",

	// Approvals
	QueryListApprovals:        "SELECT id, workflow_id, node_id, message_id, payload, metadata, data, form_definition, form_data, status, created_at, processed_at, processed_by, notes FROM approvals",
	QueryCountApprovals:       "SELECT COUNT(*) FROM approvals",
	QueryCreateApproval:       "INSERT INTO approvals (id, workflow_id, node_id, message_id, payload, metadata, data, form_definition, status, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	QueryGetApproval:          "SELECT id, workflow_id, node_id, message_id, payload, metadata, data, form_definition, form_data, status, created_at, processed_at, processed_by, notes FROM approvals WHERE id = ?",
	QueryUpdateApprovalStatus: "UPDATE approvals SET status = ?, processed_at = ?, processed_by = ?, notes = ?, form_data = ? WHERE id = ? AND (status = 'pending' OR status = '' OR status IS NULL)",
	// Suspended Messages
	QueryCreateSuspendedMessage: "INSERT INTO suspended_messages (id, workflow_id, node_id, payload, metadata, data, resume_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
	QueryListSuspendedMessages:  "SELECT id, workflow_id, node_id, payload, metadata, data, resume_at, created_at FROM suspended_messages WHERE resume_at <= ?",
	QueryDeleteSuspendedMessage: "DELETE FROM suspended_messages WHERE id = ?",

	QueryRecordDashboardSample: "INSERT INTO dashboard_history (vhost, timestamp, throughput, total_processed, total_errors, total_lag, error_rate, avg_latency_ms, active_workflows, active_workers) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
	// Ordered newest-first so LIMIT keeps the recent end of the series; the
	// caller reverses into the oldest-first order the chart plots.
	QueryGetDashboardHistory:   "SELECT timestamp, vhost, throughput, total_processed, total_errors, total_lag, error_rate, avg_latency_ms, active_workflows, active_workers FROM dashboard_history WHERE vhost = ? AND timestamp >= ? ORDER BY timestamp DESC LIMIT ?",
	QueryPurgeDashboardHistory: "DELETE FROM dashboard_history WHERE timestamp < ?",
}

var driverOverrides = map[string]map[string]string{
	"mysql": {
		QueryUpsertMessageTrace: "INSERT INTO message_traces (workflow_id, message_id, started_at, last_step_at, duration_ms, step_count, error_count) VALUES (?, ?, ?, ?, ?, 1, ?) ON DUPLICATE KEY UPDATE last_step_at = VALUES(last_step_at), duration_ms = duration_ms + VALUES(duration_ms), step_count = step_count + 1, error_count = error_count + VALUES(error_count)",
		QueryUpdateNodeState:    "INSERT INTO workflow_node_states (workflow_id, node_id, state) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE state = VALUES(state)",
		QuerySaveSetting:        "INSERT INTO settings (`key`, value) VALUES (?, ?) ON DUPLICATE KEY UPDATE value = VALUES(value)",
	},
	"pgx": {
		QueryUpdateNodeState: "INSERT INTO workflow_node_states (workflow_id, node_id, state) VALUES ($1, $2, $3) ON CONFLICT(workflow_id, node_id) DO UPDATE SET state = excluded.state",
		QuerySaveSetting:     "INSERT INTO settings (key, value) VALUES ($1, $2) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
	},
	"sqlserver": {
		QueryDeadLetterTopError: "SELECT TOP 1 error, COUNT(*) FROM dead_letters%s GROUP BY error ORDER BY COUNT(*) DESC, error",
		// SQL Server has no LIMIT. OFFSET/FETCH keeps the limit the last
		// argument, as it is in the common query.
		QueryListMLPredictionLogs: "SELECT version, timestamp, inputs, outputs, latency_ms, caller_kind, caller_id FROM ml_prediction_logs WHERE vhost = ? AND model = ? ORDER BY timestamp DESC OFFSET 0 ROWS FETCH NEXT ? ROWS ONLY",
		// OFFSET/FETCH again. The offset comes before the page size here, the
		// other way round from LIMIT/OFFSET; ListMLJobs passes them so.
		QueryListMLJobs:              "SELECT id, vhost, model, kind, status, progress, progress_message, NULL, NULL, result_ref, error, callback_url, callback_status, callback_attempts, callback_next_at, callback_error, caller_kind, created_by, cancel_requested, attempts, claimed_by, claim_until, created_at, started_at, finished_at, expires_at FROM ml_jobs WHERE vhost = ? AND (? = '' OR model = ?) AND (? = '' OR status = ?) ORDER BY created_at DESC, id DESC OFFSET ? ROWS FETCH NEXT ? ROWS ONLY",
		QueryMLJobClaimCandidates:    "SELECT TOP 10 id FROM ml_jobs WHERE (status = 'queued' OR (status = 'running' AND (claim_until IS NULL OR claim_until < ?))) ORDER BY created_at, id",
		QueryMLJobCallbackCandidates: "SELECT TOP 10 id FROM ml_jobs WHERE callback_status = 'pending' AND callback_next_at <= ? AND (claimed_by IS NULL OR claim_until IS NULL OR claim_until < ?) ORDER BY callback_next_at, id",
		// SQL Server has no upsert, so this is a MERGE like the two below it.
		// Without it this key fell through to the SQLite spelling and every
		// attempt to persist a node's state was rejected as bad syntax.
		QueryUpdateNodeState:    "MERGE workflow_node_states WITH (HOLDLOCK) AS t USING (SELECT @p1 AS workflow_id, @p2 AS node_id, @p3 AS state) AS s ON t.workflow_id = s.workflow_id AND t.node_id = s.node_id WHEN MATCHED THEN UPDATE SET state = s.state WHEN NOT MATCHED THEN INSERT (workflow_id, node_id, state) VALUES (s.workflow_id, s.node_id, s.state);",
		QueryUpsertMessageTrace: "MERGE message_traces WITH (HOLDLOCK) AS t USING (SELECT @p1 AS workflow_id, @p2 AS message_id, @p3 AS started_at, @p4 AS last_step_at, @p5 AS duration_ms, @p6 AS error_count) AS s ON t.workflow_id = s.workflow_id AND t.message_id = s.message_id WHEN MATCHED THEN UPDATE SET last_step_at = s.last_step_at, duration_ms = t.duration_ms + s.duration_ms, step_count = t.step_count + 1, error_count = t.error_count + s.error_count WHEN NOT MATCHED THEN INSERT (workflow_id, message_id, started_at, last_step_at, duration_ms, step_count, error_count) VALUES (s.workflow_id, s.message_id, s.started_at, s.last_step_at, s.duration_ms, 1, s.error_count);",
		QuerySaveSetting:        "MERGE settings WITH (HOLDLOCK) AS t USING (SELECT @p1 AS [key], @p2 AS value) AS s ON t.[key] = s.[key] WHEN MATCHED THEN UPDATE SET value = s.value WHEN NOT MATCHED THEN INSERT([key], value) VALUES(s.[key], s.value);",
	},
}
