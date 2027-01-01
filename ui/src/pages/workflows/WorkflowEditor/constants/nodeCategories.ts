import { 
  IconAdjustments, IconArrowsSplit, IconChecklist, IconCircles, IconCloud, IconCloudUpload, IconDatabase, 
  IconDeviceFloppy, IconEye, IconFileSpreadsheet, IconFilter, IconGitBranch, IconGitMerge, IconHistory, 
  IconMail, IconMessage, IconPlaylist, IconSearch, IconSettingsAutomation, IconShieldLock, 
  IconTerminal2, IconVariable, IconWorld, IconCircleCheck, IconChartBar, IconCode, 
  IconTable, IconBroadcast, IconRefresh, IconLetterCase, IconPercentage, IconTableExport, IconNumbers,
  IconDatabaseExport, IconNote, IconTag, IconBrandDiscord, IconBrandSlack, IconBrandTwitter, 
  IconBrandFacebook, IconBrandInstagram, IconBrandLinkedin, IconBrandTiktok, IconExternalLink, IconLock, IconLockOpen, IconSitemap,
  IconSparkles, IconTextScan2, IconTags, IconFileDescription, IconLanguage, IconVector, IconDatabaseSearch, IconRobot, IconBrain, IconSchool,
  IconLayoutList, IconStack2, IconArrowsMaximize, IconBraces, IconTemplate, IconGitCompare, IconFileSearch, IconMapPin,
  IconScale, IconBinary, IconChartHistogram, IconTimeline, IconAlertTriangle, IconBolt, IconMessageCheck,
  IconBoxMultiple, IconLogin, IconLogout, IconCpu, IconFingerprint, IconLink, IconWorldCog
} from '@tabler/icons-react';

export const NODE_CATEGORIES = [
  {
    title: 'Common Transformations',
    group: 'transformations',
    items: [
      { type: 'transformation', refId: 'new', label: 'Mapping', subType: 'mapping', icon: IconFilter, color: 'violet', description: 'Map fields and reshape payloads' },
      { type: 'transformation', refId: 'new', label: 'Set Fields', subType: 'set', icon: IconVariable, color: 'violet', description: 'Add or override fields' },
      { type: 'transformation', refId: 'new', label: 'Expand List (Foreach)', subType: 'foreach', icon: IconCircles, color: 'violet', description: 'Expand a list onto the same record' },
      { type: 'transformation', refId: 'new', label: 'Filter', subType: 'filter_data', icon: IconEye, color: 'violet', description: 'Keep or drop records by condition' },
      { type: 'transformation', refId: 'new', label: 'Join / Enrich', subType: 'join', icon: IconGitMerge, color: 'violet', description: 'Join with data from state store' },
      { type: 'transformation', refId: 'new', label: 'Data Quality Scorer', subType: 'dq_scorer', icon: IconChecklist, color: 'orange', description: 'Score data completeness and quality' },
      { type: 'transformation', refId: 'new', label: 'Statistical Validation', subType: 'stat_validator', icon: IconChecklist, color: 'orange', description: 'Detect anomalies using drift detection' },
      { type: 'validator', refId: 'new', label: 'Validator', subType: 'validator', icon: IconChecklist, color: 'orange', description: 'Validate required fields and formats' },
      { type: 'transformation', refId: 'new', label: 'Mask Data', subType: 'mask', icon: IconShieldLock, color: 'violet', description: 'Mask or hash sensitive values' },
      { type: 'transformation', refId: 'new', label: 'Encrypt Fields', subType: 'encrypt', icon: IconLock, color: 'violet', description: 'Encrypt named fields with AES-256-GCM' },
      { type: 'transformation', refId: 'new', label: 'Decrypt Fields', subType: 'decrypt', icon: IconLockOpen, color: 'violet', description: 'Decrypt fields encrypted by an encrypt node' },
      { type: 'transformation', refId: 'new', label: 'Rate Limit', subType: 'rate_limit', icon: IconAdjustments, color: 'violet', description: 'Throttle message flow' },
    ]
  },
  {
    title: 'Logic & Flow',
    group: 'transformations',
    items: [
      { type: 'join', refId: 'new', label: 'Stateful Join', subType: 'join', icon: IconGitMerge, color: 'indigo', description: 'Wait and join multiple events by key' },
      { type: 'circuit_breaker', refId: 'new', label: 'Circuit Breaker', subType: 'cb', icon: IconShieldLock, color: 'red', description: 'Stop flow on failure threshold' },
      { type: 'condition', refId: 'new', label: 'Condition (If)', subType: 'condition', icon: IconArrowsSplit, color: 'indigo', description: 'Branch flow by boolean rule' },
      { type: 'router', refId: 'new', label: 'Content Router', subType: 'router', icon: IconArrowsSplit, color: 'indigo', description: 'Route by pattern-based rules' },
      { type: 'switch', refId: 'new', label: 'Switch', subType: 'switch', icon: IconGitBranch, color: 'orange', description: 'Route by multi-case expression' },
      { type: 'foreach', refId: 'new', label: 'Foreach (Fan-out)', subType: 'foreach', icon: IconCircles, color: 'indigo', description: 'Split into one message per item; downstream runs for each' },
      { type: 'merge', refId: 'new', label: 'Merge', subType: 'merge', icon: IconGitMerge, color: 'cyan', description: 'Join multiple paths' },
      { type: 'wait', refId: 'new', label: 'Wait (Pause)', subType: 'wait', icon: IconHistory, color: 'indigo', description: 'Pause execution for a specific duration (supports long-running)' },
      { type: 'transformation', refId: 'new', label: 'Aggregate', subType: 'aggregate', icon: IconDatabase, color: 'pink', description: 'Group and summarize records' },
      { type: 'stateful', refId: 'new', label: 'Stateful', subType: 'stateful', icon: IconDatabase, color: 'pink', description: 'Store and recall workflow state' },
      { type: 'call_subflow', refId: 'new', label: 'Run sub-flow', subType: 'call_subflow', icon: IconBoxMultiple, color: 'violet', description: 'Run a reusable sub-flow on the record and use its result' },
      { type: 'subflow_input', refId: 'new', label: 'Sub-flow input', subType: 'subflow_input', icon: IconLogin, color: 'violet', description: 'Start a sub-flow here: the fields a caller passes in' },
      { type: 'subflow_return', refId: 'new', label: 'Return', subType: 'subflow_return', icon: IconLogout, color: 'violet', description: 'End a sub-flow here and hand the record back to its caller' },
      { type: 'approval', refId: 'new', label: 'Approval (Human Gate)', subType: 'approval', icon: IconCircleCheck, color: 'green', description: 'Pause execution until approved or rejected' },
    ]
  },
  {
    // AI Enrichment and AI Mapper used to be offered under Advanced
    // Transformations. Their editors stay registered (configs/registry.ts) so
    // workflows that use them still open; new work uses these nodes.
    title: 'AI',
    group: 'transformations',
    items: [
      { type: 'transformation', refId: 'new', label: 'AI Prompt', subType: 'ai_prompt', icon: IconSparkles, color: 'grape', description: 'Ask a model and write its answer to the record' },
      { type: 'transformation', refId: 'new', label: 'AI Extract', subType: 'ai_extract', icon: IconTextScan2, color: 'grape', description: 'Pull structured fields out of text with a JSON Schema' },
      { type: 'ai_classify', refId: 'new', label: 'AI Classify', subType: 'ai_classify', icon: IconTags, color: 'grape', description: 'Route each record by the label a model picks' },
      { type: 'ai_agent', refId: 'new', label: 'AI Agent', subType: 'ai_agent', icon: IconRobot, color: 'grape', description: 'Let a model reach a goal with the tools you allow; writes wait for approval' },
      { type: 'browser_robot', refId: 'new', label: 'Browser Robot', subType: 'browser_robot', icon: IconWorldCog, color: 'grape', description: 'Work on a website that has no API: sign in, fill in forms and read pages; submits wait for approval' },
      { type: 'transformation', refId: 'new', label: 'Summarize', subType: 'ai_prompt', icon: IconFileDescription, color: 'grape', description: 'Summarise each record in a few sentences', defaults: { prompt: 'Summarise the input in three sentences.', includeData: true } },
      { type: 'transformation', refId: 'new', label: 'Translate', subType: 'ai_prompt', icon: IconLanguage, color: 'grape', description: 'Translate each record\'s text with a model', defaults: { prompt: 'Translate the text values of the input into English. Answer with the translation only.', includeData: true } },
      { type: 'transformation', refId: 'new', label: 'AI Embed', subType: 'ai_embed', icon: IconVector, color: 'grape', description: 'Turn text into a vector for semantic search' },
      { type: 'transformation', refId: 'new', label: 'AI Retrieve', subType: 'ai_retrieve', icon: IconDatabaseSearch, color: 'grape', description: 'Find the closest documents in a vector store (RAG)' },
      { type: 'transformation', refId: 'new', label: 'Ask Documents', subType: 'mimir_ask', icon: IconFileSearch, color: 'grape', description: 'Ask a mimir-server document collection and keep the cited passages' },
    ]
  },
  {
    title: 'Advanced Transformations',
    group: 'transformations',
    items: [
      { type: 'transformation', refId: 'new', label: 'DB Lookup', subType: 'db_lookup', icon: IconSearch, color: 'teal', description: 'Enrich data from a database' },
      { type: 'transformation', refId: 'new', label: 'API Lookup', subType: 'api_lookup', icon: IconCloud, color: 'teal', description: 'Fetch and merge from HTTP APIs' },
      { type: 'transformation', refId: 'new', label: 'Redis Lookup', subType: 'redis_lookup', icon: IconBolt, color: 'teal', description: 'Read a key from Redis and merge it' },
      { type: 'transformation', refId: 'new', label: 'Redis Set', subType: 'redis_set', icon: IconBolt, color: 'teal', description: 'Write a Redis key and pass the record on' },
      { type: 'transformation', refId: 'new', label: 'Panmail Providers', subType: 'panmail_providers', icon: IconMail, color: 'teal', description: 'List a panmail tenant\'s email providers' },
      { type: 'transformation', refId: 'new', label: 'Metis Decision', subType: 'metis_decide', icon: IconSitemap, color: 'teal', description: 'Run a Metis decision table (DMN) on the record', defaults: { targetField: 'decision', inputs: [{ name: '', field: '' }] } as Record<string, unknown> },
      { type: 'transformation', refId: 'new', label: 'Short Link', subType: 'short_link', icon: IconLink, color: 'teal', description: 'Shorten an address in the record on your short server', defaults: { targetField: 'short_url' } as Record<string, unknown> },
      { type: 'transformation', refId: 'new', label: 'Pipeline', subType: 'pipeline', icon: IconPlaylist, color: 'teal', description: 'Compose multiple steps' },
      { type: 'transformation', refId: 'new', label: 'Lua Script', subType: 'lua', icon: IconCode, color: 'teal', description: 'Custom logic with Lua' },
      { type: 'transformation', refId: 'new', label: 'WASM Transform', subType: 'wasm', icon: IconTerminal2, color: 'teal', description: 'Run high-performance WebAssembly' },
      { type: 'transformation', refId: 'new', label: 'Advanced', subType: 'advanced', icon: IconCode, color: 'teal', description: 'Power-user transforms' },
      { type: 'transformation', refId: 'new', label: 'Pivot', subType: 'pivot', icon: IconTable, color: 'teal', description: 'Rotate rows into columns' },
      { type: 'transformation', refId: 'new', label: 'Multicast', subType: 'multicast', icon: IconBroadcast, color: 'teal', description: 'Clone message to multiple branches' },
      { type: 'transformation', refId: 'new', label: 'Reference Lookup', subType: 'reference_lookup', icon: IconFileSearch, color: 'teal', description: 'Enrich from a CSV or Excel file held in memory' },
      { type: 'transformation', refId: 'new', label: 'Geo', subType: 'geo', icon: IconMapPin, color: 'teal', description: 'Distance between points, or point in a polygon' },
    ]
  },
  {
    title: 'Structure & Parsing',
    group: 'transformations',
    items: [
      { type: 'transformation', refId: 'new', label: 'Flatten', subType: 'flatten', icon: IconLayoutList, color: 'cyan', description: 'Nested objects to one level of joined keys' },
      { type: 'transformation', refId: 'new', label: 'Unflatten', subType: 'unflatten', icon: IconStack2, color: 'cyan', description: 'Joined keys back to nested objects' },
      { type: 'explode', refId: 'new', label: 'Explode', subType: 'explode', icon: IconArrowsMaximize, color: 'cyan', description: 'One record per array element, other fields kept' },
      { type: 'transformation', refId: 'new', label: 'Parse Field', subType: 'parse_field', icon: IconBraces, color: 'cyan', description: 'Parse JSON, CSV, XML or key=value text' },
      { type: 'transformation', refId: 'new', label: 'Read File', subType: 'read_file', icon: IconFileSpreadsheet, color: 'cyan', description: 'Read an uploaded Excel, CSV, JSON, XML, text or Word file into rows' },
      { type: 'transformation', refId: 'new', label: 'Template', subType: 'template_render', icon: IconTemplate, color: 'cyan', description: 'Render a text template into a field' },
      { type: 'transformation', refId: 'new', label: 'Field Diff (CDC)', subType: 'field_diff', icon: IconGitCompare, color: 'cyan', description: 'Only the columns a change event changed' },
    ]
  },
  {
    title: 'Machine Learning',
    group: 'transformations',
    items: [
      { type: 'transformation', refId: 'new', label: 'Predict', subType: 'ml_predict', icon: IconBrain, color: 'grape', description: 'Score each record with a registered model' },
      { type: 'transformation', refId: 'new', label: 'Feedback', subType: 'ml_feedback', icon: IconMessageCheck, color: 'grape', description: 'Tell a mimir model the real answer to an earlier prediction' },
      { type: 'transformation', refId: 'new', label: 'Train Model', subType: 'ml_train', icon: IconSchool, color: 'grape', description: 'Train a new model version on a dataset' },
      { type: 'ml_recommend_build', refId: 'new', label: 'Build Recommendations', subType: 'ml_recommend_build', icon: IconTableExport, color: 'grape', description: 'Every list of a recommendation model, one message per row' },
    ]
  },
  {
    title: 'Feature Engineering',
    group: 'transformations',
    items: [
      { type: 'transformation', refId: 'new', label: 'Scale', subType: 'scale', icon: IconScale, color: 'grape', description: 'Min-max or z-score with fitted statistics' },
      { type: 'transformation', refId: 'new', label: 'Encode', subType: 'encode', icon: IconBinary, color: 'grape', description: 'One-hot, label or hash-bucket a category' },
      { type: 'transformation', refId: 'new', label: 'Bucketize', subType: 'bucketize', icon: IconChartHistogram, color: 'grape', description: 'Put a number into labelled bins' },
      { type: 'transformation', refId: 'new', label: 'Rolling Features', subType: 'rolling', icon: IconTimeline, color: 'grape', description: 'Per-key count, sum, mean, std, min, max over recent records' },
      { type: 'transformation', refId: 'new', label: 'Anomaly Score', subType: 'anomaly_score', icon: IconAlertTriangle, color: 'grape', description: 'Flag values far from their key\'s recent history' },
    ]
  },
  {
    title: 'Data Flow (SSIS)',
    group: 'transformations',
    items: [
      { type: 'transformation', refId: 'new', label: 'Data Conversion', subType: 'data_conversion', icon: IconRefresh, color: 'blue', description: 'Explicit type casting, one row per field' },
      { type: 'transformation', refId: 'new', label: 'Character Map', subType: 'char_map', icon: IconLetterCase, color: 'blue', description: 'String normalization (Upper, Lower, Trim)' },
      { type: 'transformation', refId: 'new', label: 'Audit', subType: 'audit', icon: IconHistory, color: 'blue', description: 'Inject execution metadata' },
      { type: 'transformation', refId: 'new', label: 'Sampling', subType: 'sampling', icon: IconPercentage, color: 'blue', description: 'Percentage or row-based sampling' },
      { type: 'transformation', refId: 'new', label: 'Fuzzy Lookup', subType: 'fuzzy_lookup', icon: IconSearch, color: 'blue', description: 'Approximate string matching' },
      { type: 'transformation', refId: 'new', label: 'Term Extraction', subType: 'term_extraction', icon: IconTag, color: 'blue', description: 'Extract keywords from text' },
      { type: 'transformation', refId: 'new', label: 'Unpivot', subType: 'unpivot', icon: IconTableExport, color: 'blue', description: 'Rotate columns to rows' },
      { type: 'transformation', refId: 'new', label: 'Row Count', subType: 'row_count', icon: IconNumbers, color: 'blue', description: 'Track message counts in state' },
      { type: 'transformation', refId: 'new', label: 'Execute SQL', subType: 'execute_sql', icon: IconDatabaseExport, color: 'blue', description: 'Execute action SQL per record' },
      { type: 'transformation', refId: 'new', label: 'SCD', subType: 'scd', icon: IconHistory, color: 'blue', description: 'Slowly Changing Dimension logic' },
    ]
  },
  {
    title: 'Databases',
    group: 'sources',
    items: [
      { type: 'source', refId: 'new', label: 'PostgreSQL', subType: 'postgres', icon: IconDatabase, color: 'blue', description: 'CDC & query capture from Postgres' },
      { type: 'source', refId: 'new', label: 'MySQL', subType: 'mysql', icon: IconDatabase, color: 'blue', description: 'CDC from MySQL binlog' },
      { type: 'source', refId: 'new', label: 'MariaDB', subType: 'mariadb', icon: IconDatabase, color: 'blue', description: 'CDC from MariaDB binlog' },
      { type: 'source', refId: 'new', label: 'SQL Server', subType: 'mssql', icon: IconDatabase, color: 'blue', description: 'CDC/read from SQL Server' },
      { type: 'source', refId: 'new', label: 'Oracle', subType: 'oracle', icon: IconDatabase, color: 'blue', description: 'CDC/read from Oracle' },
      { type: 'source', refId: 'new', label: 'MongoDB', subType: 'mongodb', icon: IconDatabase, color: 'blue', description: 'Change streams from MongoDB' },
      { type: 'source', refId: 'new', label: 'Cassandra', subType: 'cassandra', icon: IconDatabase, color: 'blue', description: 'Read from Cassandra' },
      { type: 'source', refId: 'new', label: 'SQLite', subType: 'sqlite', icon: IconDatabase, color: 'blue', description: 'Local SQLite file as source' },
      { type: 'source', refId: 'new', label: 'ClickHouse', subType: 'clickhouse', icon: IconDatabase, color: 'blue', description: 'Ingest from ClickHouse' },
      { type: 'source', refId: 'new', label: 'YugabyteDB', subType: 'yugabyte', icon: IconDatabase, color: 'blue', description: 'CDC/read from Yugabyte' },
      { type: 'source', refId: 'new', label: 'IBM DB2', subType: 'db2', icon: IconDatabase, color: 'blue', description: 'CDC/read from DB2' },
      { type: 'source', refId: 'new', label: 'ScyllaDB', subType: 'scylladb', icon: IconDatabase, color: 'blue', description: 'Read from ScyllaDB' },
      { type: 'source', refId: 'new', label: 'Event Store', subType: 'eventstore', icon: IconDatabase, color: 'blue', description: 'Replay events for projections' },
      { type: 'source', refId: 'new', label: 'Batch SQL', subType: 'batch_sql', icon: IconDatabase, color: 'blue', description: 'Scheduled full-table syncs' },
    ]
  },
  {
    title: 'Messaging & Streams',
    group: 'sources',
    items: [
      { type: 'source', refId: 'new', label: 'Kafka', subType: 'kafka', icon: IconCircles, color: 'indigo', description: 'Consume from Kafka topics' },
      { type: 'source', refId: 'new', label: 'NATS', subType: 'nats', icon: IconCircles, color: 'indigo', description: 'Consume from NATS JetStream' },
      { type: 'source', refId: 'new', label: 'RabbitMQ Stream', subType: 'rabbitmq', icon: IconCircles, color: 'indigo', description: 'Consume from RMQ Stream' },
      { type: 'source', refId: 'new', label: 'RabbitMQ Queue', subType: 'rabbitmq_queue', icon: IconCircles, color: 'indigo', description: 'Consume from AMQP queues' },
      { type: 'source', refId: 'new', label: 'Redis Stream', subType: 'redis', icon: IconCircles, color: 'indigo', description: 'Consume from Redis Streams' },
      { type: 'source', refId: 'new', label: 'WebSocket (Client)', subType: 'websocket', icon: IconBroadcast, color: 'indigo', description: 'Dial WS feed and ingest frames' },
    ]
  },
  {
    title: 'Social Media',
    group: 'sources',
    items: [
      { type: 'source', refId: 'new', label: 'Discord', subType: 'discord', icon: IconBrandDiscord, color: 'indigo', description: 'Poll messages from a Discord channel' },
      { type: 'source', refId: 'new', label: 'Slack', subType: 'slack', icon: IconBrandSlack, color: 'indigo', description: 'Poll messages from a Slack channel' },
      { type: 'source', refId: 'new', label: 'Twitter (X)', subType: 'twitter', icon: IconBrandTwitter, color: 'indigo', description: 'Poll tweets by search query' },
      { type: 'source', refId: 'new', label: 'Facebook', subType: 'facebook', icon: IconBrandFacebook, color: 'indigo', description: 'Poll posts from a Facebook Page' },
      { type: 'source', refId: 'new', label: 'Instagram', subType: 'instagram', icon: IconBrandInstagram, color: 'indigo', description: 'Poll media from Instagram Business account' },
      { type: 'source', refId: 'new', label: 'LinkedIn', subType: 'linkedin', icon: IconBrandLinkedin, color: 'indigo', description: 'Poll UGC posts from LinkedIn' },
      { type: 'source', refId: 'new', label: 'TikTok', subType: 'tiktok', icon: IconBrandTiktok, color: 'indigo', description: 'Poll videos from TikTok' },
    ]
  },
  {
    title: 'Enterprise',
    group: 'sources',
    items: [
      { type: 'source', refId: 'new', label: 'SAP OData', subType: 'sap', icon: IconCloud, color: 'violet', description: 'Poll data from SAP S/4HANA or ECC' },
      { type: 'source', refId: 'new', label: 'Dynamics 365', subType: 'dynamics365', icon: IconCloud, color: 'violet', description: 'Dataverse OData Web API' },
      { type: 'source', refId: 'new', label: 'Mainframe', subType: 'mainframe', icon: IconDatabase, color: 'violet', description: 'CDC for DB2 or VSAM bridge' },
    ]
  },
  {
    title: 'Others',
    group: 'sources',
    items: [
      { type: 'source', refId: 'new', label: 'Agent', subType: 'agent', icon: IconCpu, color: 'cyan', description: 'Read devices on USB, serial or the LAN through hermod-agent' },
      { type: 'source', refId: 'new', label: 'ZKTeco clock (ADMS)', subType: 'zkteco_adms', icon: IconFingerprint, color: 'cyan', description: 'Receive attendance punches that ZKTeco clocks push to Hermod' },
      { type: 'source', refId: 'new', label: 'Webhook', subType: 'webhook', icon: IconWorld, color: 'cyan', description: 'Receive HTTP POST events' },
      { type: 'source', refId: 'new', label: 'Form Submission', subType: 'form', icon: IconWorld, color: 'cyan', description: 'Accept form submissions via HTTP' },
      { type: 'source', refId: 'new', label: 'Chat', subType: 'chat', icon: IconMessage, color: 'cyan', description: 'Answer chat messages from a web widget, Slack or Telegram' },
      { type: 'source', refId: 'new', label: 'Cron / Schedule', subType: 'cron', icon: IconSettingsAutomation, color: 'cyan', description: 'Emit on a schedule' },
      { type: 'source', refId: 'new', label: 'CSV / File', subType: 'file', icon: IconFileSpreadsheet, color: 'cyan', description: 'Read rows from CSV/TSV and files' },
      { type: 'source', refId: 'new', label: 'Excel (.xlsx)', subType: 'excel', icon: IconFileSpreadsheet, color: 'cyan', description: 'Stream rows from Excel workbooks' },
      { type: 'source', refId: 'new', label: 'Google Sheets', subType: 'googlesheets', icon: IconFileSpreadsheet, color: 'cyan', description: 'Poll a Google Sheet' },
      { type: 'source', refId: 'new', label: 'Google Analytics', subType: 'googleanalytics', icon: IconChartBar, color: 'cyan', description: 'Fetch reports from GA4' },
      { type: 'source', refId: 'new', label: 'Firebase', subType: 'firebase', icon: IconDatabase, color: 'cyan', description: 'Poll Firestore collections' },
      { type: 'source', refId: 'new', label: 'HTTP Polling', subType: 'http', icon: IconCloud, color: 'cyan', description: 'Poll REST/OData APIs' },
      { type: 'source', refId: 'new', label: 'Metis (BPMN)', subType: 'metis', icon: IconSitemap, color: 'cyan', description: 'Read process instances, tasks or incidents' },
      { type: 'source', refId: 'new', label: 'Metis External Task', subType: 'metis_task', icon: IconSitemap, color: 'cyan', description: 'Run a BPMN service task and complete it with the result' },
      { type: 'source', refId: 'new', label: 'GraphQL', subType: 'graphql', icon: IconWorld, color: 'cyan', description: 'Receive GraphQL queries/mutations' },
      { type: 'source', refId: 'new', label: 'gRPC', subType: 'grpc', icon: IconTerminal2, color: 'cyan', description: 'Receive gRPC Publish calls' },
      { type: 'source', refId: 'new', label: 'WebSocket (Server)', subType: 'webhook', icon: IconBroadcast, color: 'cyan', description: 'Accept WS frames at /api/ws/in/{path}' },
    ]
  },
  {
    title: 'Databases',
    group: 'sinks',
    items: [
      { type: 'sink', refId: 'new', label: 'PostgreSQL', subType: 'postgres', icon: IconDatabase, color: 'green', description: 'Write rows to Postgres' },
      { type: 'sink', refId: 'new', label: 'MySQL', subType: 'mysql', icon: IconDatabase, color: 'green', description: 'Write rows to MySQL' },
      { type: 'sink', refId: 'new', label: 'MariaDB', subType: 'mariadb', icon: IconDatabase, color: 'green', description: 'Write rows to MariaDB' },
      { type: 'sink', refId: 'new', label: 'SQL Server', subType: 'mssql', icon: IconDatabase, color: 'green', description: 'Write rows to SQL Server' },
      { type: 'sink', refId: 'new', label: 'Oracle', subType: 'oracle', icon: IconDatabase, color: 'green', description: 'Write rows to Oracle' },
      { type: 'sink', refId: 'new', label: 'MongoDB', subType: 'mongodb', icon: IconDatabase, color: 'green', description: 'Insert docs into MongoDB' },
      { type: 'sink', refId: 'new', label: 'SQLite', subType: 'sqlite', icon: IconDatabase, color: 'green', description: 'Write rows to SQLite' },
      { type: 'sink', refId: 'new', label: 'ClickHouse', subType: 'clickhouse', icon: IconDatabase, color: 'green', description: 'Insert into ClickHouse' },
      { type: 'sink', refId: 'new', label: 'Salesforce', subType: 'salesforce', icon: IconCloudUpload, color: 'green', description: 'Bulk API 2.0 integration' },
      { type: 'sink', refId: 'new', label: 'ServiceNow', subType: 'servicenow', icon: IconExternalLink, color: 'green', description: 'Table API integration' },
      { type: 'sink', refId: 'new', label: 'Elasticsearch', subType: 'elasticsearch', icon: IconSearch, color: 'green', description: 'Index documents into Elasticsearch' },
      { type: 'sink', refId: 'new', label: 'YugabyteDB', subType: 'yugabyte', icon: IconDatabase, color: 'green', description: 'Write rows to Yugabyte' },
      { type: 'sink', refId: 'new', label: 'Snowflake', subType: 'snowflake', icon: IconDatabase, color: 'green', description: 'High-performance cloud data warehouse' },
      { type: 'sink', refId: 'new', label: 'SAP', subType: 'sap', icon: IconCloud, color: 'green', description: 'Write to SAP via OData/BAPI/IDOC' },
      { type: 'sink', refId: 'new', label: 'Dynamics 365', subType: 'dynamics365', icon: IconCloud, color: 'green', description: 'Write to Dataverse via Web API' },
      { type: 'sink', refId: 'new', label: 'Event Store', subType: 'eventstore', icon: IconDatabase, color: 'green', description: 'Unified Event Log (Event Sourcing)' },
    ]
  },
  {
    title: 'Vector Databases',
    group: 'sinks',
    items: [
      { type: 'sink', refId: 'new', label: 'Pgvector', subType: 'pgvector', icon: IconDatabase, color: 'grape', description: 'Store embeddings in Postgres' },
      { type: 'sink', refId: 'new', label: 'Pinecone', subType: 'pinecone', icon: IconCloud, color: 'grape', description: 'Managed vector database' },
      { type: 'sink', refId: 'new', label: 'Milvus', subType: 'milvus', icon: IconDatabase, color: 'grape', description: 'Open-source vector database' },
    ]
  },
  {
    title: 'ML Datasets',
    group: 'sinks',
    items: [
      { type: 'sink', refId: 'new', label: 'Collect Dataset', subType: 'ml_dataset', icon: IconSchool, color: 'grape', description: 'Append records to a dataset for training' },
    ]
  },
  {
    title: 'Messaging & Streams',
    group: 'sinks',
    items: [
      { type: 'sink', refId: 'new', label: 'Kafka', subType: 'kafka', icon: IconCircles, color: 'teal', description: 'Publish to Kafka topics' },
      { type: 'sink', refId: 'new', label: 'NATS', subType: 'nats', icon: IconCircles, color: 'teal', description: 'Publish to NATS JetStream' },
      { type: 'sink', refId: 'new', label: 'RabbitMQ Stream', subType: 'rabbitmq', icon: IconCircles, color: 'teal', description: 'Publish to RMQ Stream' },
      { type: 'sink', refId: 'new', label: 'RabbitMQ Queue / Exchange', subType: 'rabbitmq_queue', icon: IconCircles, color: 'teal', description: 'Publish to an AMQP queue or exchange (direct, topic, fanout, headers)' },
      { type: 'sink', refId: 'new', label: 'Redis Stream', subType: 'redis', icon: IconCircles, color: 'teal', description: 'Publish to Redis Streams' },
      { type: 'sink', refId: 'new', label: 'Redis Set', subType: 'redis_set', icon: IconBolt, color: 'teal', description: 'Write each record to a Redis key' },
      { type: 'sink', refId: 'new', label: 'Google Pub/Sub', subType: 'pubsub', icon: IconCircles, color: 'teal', description: 'Publish to GCP Pub/Sub' },
      { type: 'sink', refId: 'new', label: 'AWS Kinesis', subType: 'kinesis', icon: IconCircles, color: 'teal', description: 'Publish to AWS Kinesis' },
      { type: 'sink', refId: 'new', label: 'Apache Pulsar', subType: 'pulsar', icon: IconCircles, color: 'teal', description: 'Publish to Pulsar topics' },
    ]
  },
  {
    title: 'Notifications & Others',
    group: 'sinks',
    items: [
      { type: 'sink', refId: 'new', label: 'Agent device', subType: 'agent', icon: IconCpu, color: 'lime', description: 'Send a saved command to a device through hermod-agent' },
      { type: 'sink', refId: 'new', label: 'API / Webhook', subType: 'http', icon: IconCloudUpload, color: 'lime', description: 'POST events to HTTP endpoints' },
      { type: 'sink', refId: 'new', label: 'SMTP (Email)', subType: 'smtp', icon: IconMail, color: 'lime', description: 'Send messages via email' },
      { type: 'sink', refId: 'new', label: 'Panmail', subType: 'panmail', icon: IconMail, color: 'lime', description: 'Send email through a panmail gateway' },
      { type: 'sink', refId: 'new', label: 'Metis (BPMN)', subType: 'metis', icon: IconSitemap, color: 'lime', description: 'Start or advance a BPMN process' },
      { type: 'sink', refId: 'new', label: 'Telegram', subType: 'telegram', icon: IconMessage, color: 'lime', description: 'Send messages to Telegram' },
      { type: 'sink', refId: 'new', label: 'Firebase (FCM)', subType: 'fcm', icon: IconMessage, color: 'lime', description: 'Push notifications via FCM' },
      { type: 'sink', refId: 'new', label: 'File', subType: 'file', icon: IconDeviceFloppy, color: 'lime', description: 'Append to a local file' },
      { type: 'sink', refId: 'new', label: 'Stdout', subType: 'stdout', icon: IconTerminal2, color: 'lime', description: 'Print to console' },
      { type: 'sink', refId: 'new', label: 'Server-Sent Events (SSE)', subType: 'sse', icon: IconBroadcast, color: 'lime', description: 'Stream events to web clients in real-time' },
      { type: 'sink', refId: 'new', label: 'WebSocket', subType: 'websocket', icon: IconBroadcast, color: 'lime', description: 'Publish frames to a WS server' },
      { type: 'sink', refId: 'new', label: 'Google Sheets', subType: 'googlesheets', icon: IconFileSpreadsheet, color: 'lime', description: 'Write to Google Sheets' },
      { type: 'sink', refId: 'new', label: 'AWS S3', subType: 's3', icon: IconCloud, color: 'lime', description: 'Store objects in S3' },
      { type: 'sink', refId: 'new', label: 'AWS S3 Parquet', subType: 's3-parquet', icon: IconCloud, color: 'lime', description: 'Store Parquet files in S3' },
      { type: 'sink', refId: 'new', label: 'FTP / FTPS', subType: 'ftp', icon: IconCloud, color: 'lime', description: 'Upload files via FTP/FTPS' },
    ]
  },
  {
    title: 'Social Media',
    group: 'sinks',
    items: [
      { type: 'sink', refId: 'new', label: 'Discord', subType: 'discord', icon: IconBrandDiscord, color: 'pink', description: 'Post messages to Discord (Webhook or Bot)' },
      { type: 'sink', refId: 'new', label: 'Slack', subType: 'slack', icon: IconBrandSlack, color: 'pink', description: 'Post messages to Slack (Webhook or Bot)' },
      { type: 'sink', refId: 'new', label: 'Twitter (X)', subType: 'twitter', icon: IconBrandTwitter, color: 'pink', description: 'Post tweets' },
      { type: 'sink', refId: 'new', label: 'Facebook', subType: 'facebook', icon: IconBrandFacebook, color: 'pink', description: 'Post to Facebook Page feed' },
      { type: 'sink', refId: 'new', label: 'Instagram', subType: 'instagram', icon: IconBrandInstagram, color: 'pink', description: 'Publish media to Instagram' },
      { type: 'sink', refId: 'new', label: 'LinkedIn', subType: 'linkedin', icon: IconBrandLinkedin, color: 'pink', description: 'Create UGC posts on LinkedIn' },
      { type: 'sink', refId: 'new', label: 'TikTok', subType: 'tiktok', icon: IconBrandTiktok, color: 'pink', description: 'Publish videos to TikTok' },
    ]
  },
  {
    title: 'Groups & Logic',
    group: 'sinks',
    items: [
      { type: 'sink', refId: 'new', label: 'Failover Group', subType: 'failover', icon: IconArrowsSplit, color: 'orange', description: 'Primary/Secondary failover logic' },
      { type: 'sink', refId: 'new', label: 'Transactional Group (2PC)', subType: 'txgroup', icon: IconLock, color: 'orange', description: 'Write to several sinks in one transaction — all apply or none' },
      { type: 'sink', refId: 'new', label: 'Transactional SQL', subType: 'txsql', icon: IconLock, color: 'orange', description: 'Write to several tables of one database in one transaction, passing ids along' },
    ]
  },
  {
    title: 'Utilities',
    group: 'transformations',
    items: [
      { type: 'note', refId: 'new', label: 'Note', subType: 'note', icon: IconNote, color: 'yellow', description: 'Add annotations in canvas' },
    ]
  }
];

/**
 * The React key for a category card in the node palette.
 *
 * Titles are only unique within a group: "Databases", "Messaging & Streams" and
 * "Social Media" each name both a source group and a sink group. The palette's
 * combined tab renders every category in one list, so keying by title alone
 * produced three pairs of colliding keys — React then may reuse or drop the
 * wrong child, rendering one category's contents under another's heading.
 *
 * Pairing the group with the title is unique across the whole array and, unlike
 * an array index, stays stable when categories are reordered or filtered.
 */
export const categoryKey = (cat: { group: string; title: string }): string =>
  `${cat.group}:${cat.title}`;

/**
 * The node data a palette item adds on top of its type: an installed plugin's
 * id, and the item's preset settings (`defaults`) — Summarize, for instance,
 * is an ai_prompt node with its prompt filled in. Undefined when there is
 * neither, so a plain item adds nothing.
 */
export function paletteItemData(item: {
  pluginID?: string;
  defaults?: Record<string, unknown>;
}): Record<string, unknown> | undefined {
  if (!item.pluginID && !item.defaults) return undefined;
  return { ...(item.pluginID ? { pluginID: item.pluginID } : {}), ...(item.defaults ?? {}) };
}
