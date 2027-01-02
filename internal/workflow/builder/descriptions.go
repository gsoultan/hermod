// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package builder

// descriptions tells the model what each node kind does. Keys are Kind.Key.
// TestEveryCatalogueKindIsDescribed fails when a registered node has no entry
// or an entry names a node that is not registered, so this cannot drift from
// what the binary can run.
var descriptions = map[string]string{
	// Structural.
	"source": "Entry point: where records come from (webhook, chat, database CDC, queue, schedule, file...). " +
		"Set ref_id to the id of one of the available sources listed below, or leave it empty and say in " +
		`config_json which kind is needed, e.g. {"sourceType":"webhook"}. A chat source ({"sourceType":"chat"}) ` +
		`receives {conversation_id, message, user, metadata} from a web widget, Slack or Telegram and answers ` +
		`with the record's ai_output field: put an ai_prompt with memory after it to build a chatbot.`,
	"sink": "Destination a record is written to (database, queue, API, notification...). Set ref_id to " +
		"the id of one of the available sinks listed below, or leave it empty and say in config_json " +
		`which kind is needed, e.g. {"sinkType":"slack"}. {"sinkType":"ml_dataset"} is Collect Dataset: it appends ` +
		`each record as a row to a dataset of the workflow's vhost on the ML worker, for Train Model or a retrain ` +
		`policy to learn from; its sink config is {"dataset","column_mappings","mask_fields","mask_type","max_rows"}.`,

	// Node executors.
	"ai_agent": `Language-model agent that pursues a goal with a bounded loop over the tools it is given. config: ` +
		`{"provider","model","apiKey":"{{secret(\"NAME\")}}","goal","system","maxSteps","tools":[{"name","description",` +
		`"kind":"db_lookup|api_lookup|ai_retrieve|ml_predict|sink|mcp","config":{...},"nodeId":"<sink node id, for kind sink>",` +
		`"server":{"url":"https://...","headers":{"Authorization":"Bearer {{secret(\"NAME\")}}"}},"tool":"<remote tool, for kind mcp>",` +
		`"write","requireApproval","parameters":[{"name","type","description","required"}]}]}. A kind mcp tool calls ` +
		`that one tool of a remote MCP server (parameters default to its input schema). Sink tools, tools marked write, ` +
		`and mcp tools pause for human approval unless requireApproval is false; an mcp tool runs unapproved only when ` +
		`it sets "write": false and its server also marks it read-only. A kind ml_predict tool runs the vhost's model ` +
		`named in config {"model":"<name>"} on its parameters, which must be the model's features. ` +
		`Writes the answer to targetField (default "ai_agent_answer").`,
	"ai_classify": `Language-model classifier and router. config: {"provider","model","apiKey":"{{secret(\"NAME\")}}",` +
		`"labels":"billing,bug,refund","instructions","threshold","targetField"}. Each label is an outgoing ` +
		`branch: use the label as the edge's source_handle, plus "unsure" below the threshold.`,
	"approval": `Human approval gate: pauses the record until someone approves or rejects it. Branches: "approved", "rejected". config: {"brief":"{{.summary}}"}, ` +
		`a template shown to the person deciding.`,
	"browser_robot": `Works a website in a headless browser, for systems that have no API. config: {"mode":"steps|goal",` +
		`"allowedHosts":["erp.example.com"],"startUrl":"https://erp.example.com/login","steps":[{"action":` +
		`"goto|click|fill|select|press|wait|read|read_table|screenshot","selector":"<CSS selector, never a template>",` +
		`"text":"<only the element showing this>","value":"a template over the record","url","key":"Enter","as":"<field ` +
		`for read and read_table>","submit":true}],"requireApproval":true,"screenshots":"steps|last|none","timeout":"2m"}. ` +
		`Passwords go in a fill step's value as {{secret(\"NAME\")}}. Mark the click that sends the form with submit: the ` +
		`robot pauses there for human approval unless requireApproval is false. Mode goal needs "goal","provider","model",` +
		`"apiKey" and lets a model pick the actions after the steps, which then only sign in; its answer is in ` +
		`browser_robot_answer. Prefer api_lookup or a source when the system has an API. Branches: "done", "rejected".`,
	"circuit_breaker": "Stops the flow after repeated downstream failures and resumes after a cool-down.",
	"collect":         "Fan-in: waits for every item of an earlier fan-out and continues once all have arrived.",
	"condition": `If/else. config: {"field":"amount","operator":"gt","value":"100"} or {"conditions":[...]}. ` +
		`Branches: "true" and "false" (edge source_handle).`,
	"deduplicate": "Drops records already seen, by a key, within a time window.",
	"explode": `Splits a record with an array into one record per element, keeping its other fields and dropping ` +
		`the array. config: {"arrayPath":"lines","mode":"field|merge","targetField":"line","indexField","maxItems":"10000",` +
		`"keepEmpty"}. mode field puts the element in targetField (default the array's path); merge copies an object ` +
		`element's fields onto the record.`,
	"ml_recommend_build": `Builds a recommendation scenario model's answers for every salesman, customer or product ` +
		`of the vhost and emits one record per result row (model, version, recommendation_id, for_id, item_id, rank, score, ` +
		`plan_date, due_date, segment, size, brand, subcategory, suggested_qty, price_tier, channel, region, reasons_text, ` +
		`built_at), optionally writing them to a table first (due_date, segment, size, brand, subcategory, suggested_qty, ` +
		`price_tier, channel and region only when the table has ` +
		`those columns). config: {"model",` +
		`"for":"all_salesmen|all_customers|all_products","periodDays":"7","withinDays":"14","k":"20","targetSourceId","targetTable",` +
		`"targetMode":"replace|append","maxRows":"10000"}. withinDays (reorder only) keeps the customers due to order ` +
		`within that many days, overdue ones included.`,
	"foreach":      `Splits an array into one record per item; downstream nodes run for each. config: {"arrayPath":"items"}.`,
	"call_subflow": "Runs a saved sub-flow (a reusable workflow that starts at a Sub-flow input step) on the record and waits for its result. Config: subflow_id, version (a saved version number), inputs and outputs as lists of {from, to} field paths.",
	"join":         "Stateful join: waits for related events from several paths and joins them by key.",
	"log":          "Writes the record to the workflow log; passes it on unchanged.",
	"router":       "Content router: sends the record down the branch whose pattern rule it matches.",
	"stateful":     "Stores and recalls workflow state (counters, last values) between records.",
	"switch": `Multi-way branch on one field. config: {"field":"status","cases":[{"value":"open"},{"value":"closed"}]}. ` +
		`Branch names are the case values, plus "default".`,
	"validator": "Validates required fields and formats; invalid records fail the node.",
	"wait":      "Pauses the record for a duration (long waits are suspended and resumed).",

	// Transformers (node type "transformation", config.transType = the name).
	"transformation:advanced":  "Power-user field transforms with expressions.",
	"transformation:aggregate": "Groups records and computes sums, counts and averages over a window.",
	"transformation:ai_embed": `Computes an embedding vector of text for a vector store. config: {"provider","model",` +
		`"apiKey":"{{secret(\"NAME\")}}","targetField"}.`,
	"transformation:ai_enrichment": "Legacy AI enrichment; prefer transformation:ai_prompt.",
	"transformation:ai_extract": `Extracts structured fields with a language model against a JSON Schema. config: {"provider",` +
		`"model","apiKey":"{{secret(\"NAME\")}}","schema":"<JSON Schema>","instructions","targetField"}.`,
	"transformation:ai_mapper": "Legacy AI mapper; prefer transformation:ai_extract.",
	"transformation:ai_retrieve": `Retrieval for RAG: embeds a query and returns the closest documents from a vector ` +
		`store. config: {"provider","model","apiKey":"{{secret(\"NAME\")}}","store":"pgvector|pinecone","query" or ` +
		`"queryField","topK","minScore","targetField"}; pgvector also needs "connectionString" and "table", pinecone "indexHost" ` +
		`and "storeApiKey", each as a {{secret(\"NAME\")}} reference.`,
	"transformation:mimir_ask": `Asks a mimir-server's document collection a question about the record and writes the ` +
		`answer with the passages it cites. config: {"url":"http://mimir:8080","apiKey":"{{secret(\"NAME\")}}","collection":` +
		`"<collection id>","mode":"ask|search","question":"a template over the record" or "questionField":"field.path",` +
		`"sources":"3","limit":"5","maxTokens":"","targetField":"answer"}. mode ask writes {"text","finished","sources":[{"document",` +
		`"document_id","passage_id","number","score","text"}]}; mode search writes {"sources":[...]} alone, for an ai_prompt to use.`,
	"transformation:metis_decide": `Runs one of a Metis project's DMN decision tables on the record and writes the outputs ` +
		`into it; nothing changes on the Metis server. config: {"url":"https://metis.example.com","token":"{{secret(\"NAME\")}}" ` +
		`(or "username" and "password" as secret references),"projectId":"<project id>","decisionKey":"<table key, fixed; ` +
		`not a record field>","version":"" (empty is the live version),"inputs":[{"name":"<table input>","field":"field.path"}] (empty ` +
		`sends the whole record),"targetField":"decision","mergeOutputs":false,"onNoMatch":"keep|drop|fail","timeout":"10s"}. ` +
		`Writes {"values":{...},"matched","matched_rules","matched_rule_ids","decision":{"key","name","version"}}; route on ` +
		`decision.values.<output> with a switch.`,
	"transformation:ml_predict": `Calls a machine-learning model registered in the workflow's vhost and writes its ` +
		`prediction onto the record. config: {"model":"<registered model name>","inputs":{"feature":"field.path"},` +
		`"outputField":"prediction","explain":"true|false"}. Empty inputs send the whole record. explain (a mimir model ` +
		`only) also asks why and writes "explanation" {label,value,typical,contributions:[{column,value,typical,effect}]} ` +
		`into the prediction object, one more round trip per record. For a recommendation model use ` +
		`{"model","mode":"recommend","recommendFor":"user|item","idField":"customer_id","k":"10","excludeSeen":"true",` +
		`"outputField":"recommendations"}: it reads the person's (or item's) id from idField and writes a list of ` +
		`{"item","score","reason"} best first; reason "popular" marks the fallback for an id the model never saw. ` +
		`For a recommendation scenario model set recommendFor to "salesman" (a visit plan), "customer" or "product", ` +
		`plus "periodDays" for a visit plan, "withinDays" for a reorder model (only the customers due to order within that ` +
		`many days, overdue ones included), "segment" and "size" for a list of customers (only that customer category ` +
		`and size: small, medium, large or a number), "priceTier", "channel" and "region" for a list of customers (only ` +
		`that price tier, channel and region), "brand" and "subcategory" for a list of products (only that brand ` +
		`and subcategory) and "rules" (a JSON list); it writes {"id","score","rank","reasons",` +
		`"fields","due_date","overdue","products","plan_date"} best first, a customer's fields with its segment, size, price_tier, channel and region, ` +
		`a product's with its brand, subcategory, unit, pack_size and any suggested_qty and suggested_text.`,
	"transformation:ml_feedback": `Tells a model on a mimir server the real answer to one of its earlier predictions, ` +
		`once the record that knows it arrives, so the server tracks how often the model is right in use. config: ` +
		`{"model":"<registered mimir model name>","predictionIdField":"prediction.prediction_id","actualField":"<field with ` +
		`the real label or number>","outputField":"feedback"}. It writes {"right": bool, "prediction_id"}. The prediction id ` +
		`is what the ml_predict node wrote for that record earlier, so the record must carry it (a lookup or the message ` +
		`that reports the outcome). Only a model with backend "mimir" takes feedback.`,
	"transformation:ml_train": `Trains a new version of a model on a dataset held by the vhost's ML worker and writes ` +
		`the result (version, metrics, whether it went live) onto the record. config: {"model","dataset","target",` +
		`"features":"a,b,c","task":"auto|classification|regression",` +
		`"algorithm":"auto|random_forest|gradient_boosting|linear|mlp|xgboost|extra_trees|hist_gradient_boosting|` +
		`pytorch_mlp|keras_mlp|custom:<script>","preset":"quick|balanced|best",` +
		`"hiddenLayers":"64,32","epochs","batchSize","learningRate","patience","precision":"auto|float32|int8","threads",` +
		`"device":"cpu|gpu",` +
		`"goLive":"never|always|metric","goLiveMetric","goLiveMin","goLiveMax","sourceId","query","maxRows",` +
		`"outputField":"training"}. auto tries several algorithms on the training rows and keeps the best; ` +
		`preset (default balanced, auto only) sets how many and how long. A sourceId and read-only query refill ` +
		`the dataset first. Without a hermod-ml worker the built-in engine trains auto, random_forest, gradient_boosting, ` +
		`linear and mlp; the rest need the worker, pytorch_mlp and keras_mlp its -dl image. hiddenLayers..threads tune ` +
		`only mlp, pytorch_mlp and keras_mlp; precision auto keeps int8 weights when they score within a tolerance ` +
		`of float32, and threads 0 uses every CPU but one.`,
	"transformation:scale": `Rescales numeric fields with statistics fitted beforehand (never refitted). config: ` +
		`{"method":"minmax|zscore","fields":[{"field":"amount","min":0,"max":500,"targetField":"amount_scaled"}],` +
		`"stats":{"amount":{"mean":120,"std":40}},"clip":false,"onMissing":"fail|skip"}. A row without numbers ` +
		`takes them from stats; with no rows every field in stats is scaled.`,
	"transformation:encode": `Encodes a categorical field. config: {"field","method":"onehot|label|hash"}; onehot: ` +
		`{"categories":["ID","SG"],"prefix":"country_","otherBucket":true} writes one 0/1 field per category plus ` +
		`<prefix>other; label: {"mapping":{"S":0,"M":1},"unknownValue":-1,"targetField"}; hash: {"buckets":16,` +
		`"targetField"} (FNV-1a).`,
	"transformation:bucketize": `Puts a numeric field into bins. config: {"field","edges":[0,18,65,120],` +
		`"labels":["child","adult","senior"],"outOfRange":"null|clip|fail","targetField"}. Bins hold their lower edge.`,
	"transformation:rolling": `Per-key rolling features over the last N events or a time window. config: {"field",` +
		`"keyBy":"customer_id","windowType":"count|time","size":20,"window":"10m","features":["count","sum","mean",` +
		`"std","min","max"],"prefix":"amount_","maxKeys":10000,"persistent":false}. Includes the current record.`,
	"transformation:anomaly_score": `Scores a field against its per-key rolling history and flags outliers. config: ` +
		`{"field","keyBy","method":"zscore|iqr","threshold":3,"windowType":"count|time","size":50,"window":"1h",` +
		`"minEvents":10,"scoreField","flagField","persistent":false}. Writes <field>_anomaly_score and <field>_is_anomaly.`,
	"transformation:ai_prompt": `Generates text or JSON with a language model. config: {"provider","model",` +
		`"apiKey":"{{secret(\"NAME\")}}","prompt":"Answer this question: {{.question}}","system","outputMode":"text|json","targetField"}.`,
	"transformation:ai_summarize": `Writes a short summary of the record with a language model. config: {"provider","model",` +
		`"apiKey":"{{secret(\"NAME\")}}","inputFields":"body (empty sends every field)","style":"paragraph|bullets|headline",` +
		`"length":"3 (sentences or bullets)","focus":"what it must cover","language":"(empty keeps the input's)",` +
		`"targetField":"summary"}.`,
	"transformation:ai_translate": `Translates text fields of the record with a language model. config: {"provider","model",` +
		`"apiKey":"{{secret(\"NAME\")}}","fields":"title,body","targetLanguage":"English","sourceLanguage":"(empty detects it)",` +
		`"instructions","suffix":"_translated","replace":false}. Writes title_translated and body_translated; replace true ` +
		`overwrites the fields instead.`,
	"transformation:api_lookup": "Fetches data from an HTTP API and merges it into the record.",
	"transformation:audit":      "Adds execution metadata (workflow, time, node) to the record.",
	"transformation:short_link": `Makes a short link for an address in the record on the user's own short server (a URL ` +
		`shortener) and writes the short address into the record, for a message, email or QR code sent later. config: ` +
		`{"baseUrl":"https://sho.rt","apiKey":"{{secret.SHORT_KEY}}","url":"{{.after.link}}","targetField":"short_url",` +
		`"alias":"optional ending, e.g. inv-{{.after.id}}","host":"optional own domain","expiresInDays":30,` +
		`"password":"optional","onLinkError":"fail|original"}. original passes the long address on when no link can be made.`,
	"transformation:redis_set": `Writes a key in Redis and passes the record on unchanged (for a destination, use ` +
		`the redis_set sink, which takes the same config). config: {"addr":"host:6379","password":"{{secret.REDIS_PASSWORD}}",` +
		`"db":0,"tls":false,"command":"set|hset","key":"customer:{{.after.id}}","field":"{{.after.sku}}",` +
		`"value":"{{.after.name}} (empty writes the whole record)","ttl":"1h","onlyIfAbsent":false,"onError":"fail|passthrough"}.`,
	"transformation:redis_lookup": `Reads a key from Redis and merges the value into the record. config: ` +
		`{"addr":"host:6379","password":"{{secret.REDIS_PASSWORD}}","db":0,"tls":false,"command":"get|hget|hgetall",` +
		`"key":"customer:{{.after.customer_id}}","field":"{{.after.sku}}","valuePath","targetField","flattenInto",` +
		`"ttl":"1m","onMiss":"passthrough|default|fail","defaultValue"}. A JSON object or array value is merged as one.`,
	"transformation:char_map":        "String normalisation: upper, lower, trim.",
	"transformation:data_conversion": "Explicit type casting of fields (string, number, date...).",
	"transformation:db_lookup":       "Looks up rows in a database (a configured source) and merges them into the record.",
	"transformation:decrypt":         "Decrypts fields encrypted by an encrypt node.",
	"transformation:dq_scorer":       "Scores data completeness and quality.",
	"transformation:encrypt":         "Encrypts named fields with AES-256-GCM.",
	"transformation:execute_sql":     "Runs an action SQL statement per record against a configured source.",
	"transformation:fanout":          "Splits an array into one record per item (same as foreach).",
	"transformation:field_diff": `For a change event, lists the columns that differ between the before- and ` +
		`after-image as {"col":{"old","new"}}. config: {"targetField":"changes","ignoreColumns":"updated_at",` +
		`"onlyChanges":false,"dropUnchanged":false}.`,
	"transformation:flatten": `Turns nested objects into one level of joined keys ({"a":{"b":1}} -> {"a_b":1}). ` +
		`config: {"separator":"_","maxDepth":"","arrays":"index|keep","field","targetField"}; no field flattens the whole record.`,
	"transformation:geo": `Geometry on coordinates in the record, no geocoding. config: {"operation":"distance",` +
		`"lat1Field","lon1Field","lat2Field","lon2Field","unit":"km|mi|m","targetField":"distance"} or ` +
		`{"operation":"within","latField","lonField","polygon":"<GeoJSON Polygon or MultiPolygon>","targetField":"inside"}.`,
	"transformation:parse_field": `Parses a text field into structure. config: {"field","format":"json|csv|xml|kv",` +
		`"targetField","delimiter","headers","hasHeader","pairDelimiter","kvSeparator"}. csv gives an array of rows.`,
	"transformation:read_file": `Reads an uploaded file (a form upload field, an upload object, base64, text ` +
		`or bytes) into rows or text. config: {"field":"after.attachment","files":"first|all","format":"auto|xlsx|ods|` +
		`csv|tsv|json|ndjson|xml|text|docx","sheet","headerRow":1,"delimiter","typedCells":true,"skipEmptyRows":true,` +
		`"targetField":"rows","dropContents":true,"maxSizeMB":10,"maxRows":10000}. Follow with explode for one record per row.`,
	"transformation:reference_lookup": `Enriches from a CSV, TSV or Excel file held in memory and re-read when it ` +
		`changes. config: {"filePath":"<uploaded file path>","sheet","keyColumn":"code","keyField":"country_code",` +
		`"columns":"name,region","targetField","onMiss":"passthrough|fail|default","defaultValue"}.`,
	"transformation:template_render": `Renders a Go text/template over the record's fields into a field. config: ` +
		`{"template":"Hello {{.name}}","targetField":"rendered","strict":false}.`,
	"transformation:unflatten": `Rebuilds nested objects from joined keys ({"a_b":1} -> {"a":{"b":1}}); the ` +
		`inverse of flatten with the same config.`,
	"transformation:filter_data":       `Keeps or drops records by condition. config: {"conditions":"[{\"field\":\"status\",\"operator\":\"eq\",\"value\":\"paid\"}]"}.`,
	"transformation:foreach":           `Expands a list onto the same record. config: {"arrayPath":"items"}.`,
	"transformation:fuzzy_lookup":      "Approximate string matching against a reference set.",
	"transformation:join":              "Joins the record with data held in the state store.",
	"transformation:lua":               "Custom logic in a Lua script.",
	"transformation:mapping":           "Maps and reshapes fields into a new structure.",
	"transformation:mask":              "Masks or hashes sensitive values (PII).",
	"transformation:multicast":         "Clones the record to several branches.",
	"transformation:panmail_providers": "Lists a panmail tenant's email providers.",
	"transformation:pivot":             "Rotates rows into columns.",
	"transformation:rate_limit":        "Throttles the message flow.",
	"transformation:row_count":         "Counts records into workflow state.",
	"transformation:sampling":          "Passes a percentage or every Nth record.",
	"transformation:scd":               "Slowly Changing Dimension handling.",
	"transformation:set":               `Adds or overrides fields. config: {"column.<field>":"<expression or literal>"}.`,
	"transformation:stat_validator":    "Detects statistical anomalies and drift in numeric fields.",
	"transformation:term_extraction":   "Extracts keywords from text.",
	"transformation:unpivot":           "Rotates columns into rows.",
	"transformation:validate":          "Validates records by condition (same rules as filter_data); failures are reported.",
	"transformation:validator":         "Validates required fields and formats.",
	"transformation:wasm":              "Runs a WebAssembly module.",
}
