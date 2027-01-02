// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package factory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"crypto/tls"
	"crypto/x509"

	"github.com/gsoultan/gsmail"
	gsmailSmtp "github.com/gsoultan/gsmail/smtp"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/agenthub"
	"github.com/gsoultan/hermod/internal/config"
	"github.com/gsoultan/hermod/pkg/comm/eventstore"
	jsonfmt "github.com/gsoultan/hermod/pkg/comm/formatter/json"
	srformat "github.com/gsoultan/hermod/pkg/comm/formatter/schemaregistry"
	"github.com/gsoultan/hermod/pkg/comm/reply"
	"github.com/gsoultan/hermod/pkg/comm/sink"
	agentsink "github.com/gsoultan/hermod/pkg/comm/sink/agent"
	sinkcassandra "github.com/gsoultan/hermod/pkg/comm/sink/cassandra"
	sinkclickhouse "github.com/gsoultan/hermod/pkg/comm/sink/clickhouse"
	"github.com/gsoultan/hermod/pkg/comm/sink/discord"
	sinkdynamics365 "github.com/gsoultan/hermod/pkg/comm/sink/dynamics365"
	"github.com/gsoultan/hermod/pkg/comm/sink/elasticsearch"
	"github.com/gsoultan/hermod/pkg/comm/sink/facebook"
	sinkfcm "github.com/gsoultan/hermod/pkg/comm/sink/fcm"
	"github.com/gsoultan/hermod/pkg/comm/sink/file"
	sinkftp "github.com/gsoultan/hermod/pkg/comm/sink/ftp"
	sinkgooglesheets "github.com/gsoultan/hermod/pkg/comm/sink/googlesheets"
	sinkhttp "github.com/gsoultan/hermod/pkg/comm/sink/http"
	"github.com/gsoultan/hermod/pkg/comm/sink/instagram"
	sinkkafka "github.com/gsoultan/hermod/pkg/comm/sink/kafka"
	"github.com/gsoultan/hermod/pkg/comm/sink/kinesis"
	"github.com/gsoultan/hermod/pkg/comm/sink/linkedin"
	sinkmetis "github.com/gsoultan/hermod/pkg/comm/sink/metis"
	"github.com/gsoultan/hermod/pkg/comm/sink/mldataset"
	sinkmongodb "github.com/gsoultan/hermod/pkg/comm/sink/mongodb"
	sinkmqtt "github.com/gsoultan/hermod/pkg/comm/sink/mqtt"
	sinkmssql "github.com/gsoultan/hermod/pkg/comm/sink/mssql"
	sinkmysql "github.com/gsoultan/hermod/pkg/comm/sink/mysql"
	sinknats "github.com/gsoultan/hermod/pkg/comm/sink/nats"
	sinkoracle "github.com/gsoultan/hermod/pkg/comm/sink/oracle"
	sinkpanmail "github.com/gsoultan/hermod/pkg/comm/sink/panmail"
	"github.com/gsoultan/hermod/pkg/comm/sink/pgvector"
	sinkpostgres "github.com/gsoultan/hermod/pkg/comm/sink/postgres"
	"github.com/gsoultan/hermod/pkg/comm/sink/pubsub"
	"github.com/gsoultan/hermod/pkg/comm/sink/pulsar"
	sinkrabbitmq "github.com/gsoultan/hermod/pkg/comm/sink/rabbitmq"
	sinkredis "github.com/gsoultan/hermod/pkg/comm/sink/redis"
	sinkredisset "github.com/gsoultan/hermod/pkg/comm/sink/redisset"
	"github.com/gsoultan/hermod/pkg/comm/sink/s3"
	"github.com/gsoultan/hermod/pkg/comm/sink/s3parquet"
	"github.com/gsoultan/hermod/pkg/comm/sink/salesforce"
	sinksap "github.com/gsoultan/hermod/pkg/comm/sink/sap"
	"github.com/gsoultan/hermod/pkg/comm/sink/servicenow"
	"github.com/gsoultan/hermod/pkg/comm/sink/slack"
	"github.com/gsoultan/hermod/pkg/comm/sink/smtp"
	"github.com/gsoultan/hermod/pkg/comm/sink/snowflake"
	sinksqlite "github.com/gsoultan/hermod/pkg/comm/sink/sqlite"
	"github.com/gsoultan/hermod/pkg/comm/sink/sse"
	"github.com/gsoultan/hermod/pkg/comm/sink/stdout"
	"github.com/gsoultan/hermod/pkg/comm/sink/telegram"
	sinktiktok "github.com/gsoultan/hermod/pkg/comm/sink/tiktok"
	"github.com/gsoultan/hermod/pkg/comm/sink/twitter"
	sinkws "github.com/gsoultan/hermod/pkg/comm/sink/websocket"
	"github.com/gsoultan/hermod/pkg/comm/source"
	agentsource "github.com/gsoultan/hermod/pkg/comm/source/agent"
	sourcecassandra "github.com/gsoultan/hermod/pkg/comm/source/cassandra"
	sourceclickhouse "github.com/gsoultan/hermod/pkg/comm/source/clickhouse"
	"github.com/gsoultan/hermod/pkg/comm/source/cron"
	"github.com/gsoultan/hermod/pkg/comm/source/db2"
	sourcediscord "github.com/gsoultan/hermod/pkg/comm/source/discord"
	sourcedynamics365 "github.com/gsoultan/hermod/pkg/comm/source/dynamics365"
	sourceexcel "github.com/gsoultan/hermod/pkg/comm/source/excel"
	sourcefacebook "github.com/gsoultan/hermod/pkg/comm/source/facebook"
	sourcefile "github.com/gsoultan/hermod/pkg/comm/source/file"
	"github.com/gsoultan/hermod/pkg/comm/source/firebase"
	sourceform "github.com/gsoultan/hermod/pkg/comm/source/form"
	"github.com/gsoultan/hermod/pkg/comm/source/googleanalytics"
	sourcegooglesheets "github.com/gsoultan/hermod/pkg/comm/source/googlesheets"
	sourcegraphql "github.com/gsoultan/hermod/pkg/comm/source/graphql"
	grpcsource "github.com/gsoultan/hermod/pkg/comm/source/grpc"
	sourcehttp "github.com/gsoultan/hermod/pkg/comm/source/http"
	sourceinstagram "github.com/gsoultan/hermod/pkg/comm/source/instagram"
	sourcekafka "github.com/gsoultan/hermod/pkg/comm/source/kafka"
	sourcelinkedin "github.com/gsoultan/hermod/pkg/comm/source/linkedin"
	sourcemainframe "github.com/gsoultan/hermod/pkg/comm/source/mainframe"
	"github.com/gsoultan/hermod/pkg/comm/source/mariadb"
	sourcemetis "github.com/gsoultan/hermod/pkg/comm/source/metis"
	sourcemongodb "github.com/gsoultan/hermod/pkg/comm/source/mongodb"
	sourcemqtt "github.com/gsoultan/hermod/pkg/comm/source/mqtt"
	"github.com/gsoultan/hermod/pkg/comm/source/mssql"
	"github.com/gsoultan/hermod/pkg/comm/source/mysql"
	sourcenats "github.com/gsoultan/hermod/pkg/comm/source/nats"
	"github.com/gsoultan/hermod/pkg/comm/source/oracle"
	sourcepostgres "github.com/gsoultan/hermod/pkg/comm/source/postgres"
	sourcerabbitmq "github.com/gsoultan/hermod/pkg/comm/source/rabbitmq"
	sourceredis "github.com/gsoultan/hermod/pkg/comm/source/redis"
	sourcesap "github.com/gsoultan/hermod/pkg/comm/source/sap"
	sourcescylladb "github.com/gsoultan/hermod/pkg/comm/source/scylladb"
	sourceslack "github.com/gsoultan/hermod/pkg/comm/source/slack"
	sourcesqlite "github.com/gsoultan/hermod/pkg/comm/source/sqlite"
	sourcetiktok "github.com/gsoultan/hermod/pkg/comm/source/tiktok"
	sourcetwitter "github.com/gsoultan/hermod/pkg/comm/source/twitter"
	"github.com/gsoultan/hermod/pkg/comm/source/webhook"
	sourcews "github.com/gsoultan/hermod/pkg/comm/source/websocket"
	"github.com/gsoultan/hermod/pkg/comm/source/yugabyte"
	zktecosource "github.com/gsoultan/hermod/pkg/comm/source/zkteco"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/infra/compression"
	"github.com/gsoultan/hermod/pkg/infra/pgxutil"
	srclient "github.com/gsoultan/hermod/pkg/infra/schemaregistry"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
	"github.com/gsoultan/hermod/pkg/ml/worker"
)

type wasmSinkAdapter struct {
	transformer transformer.Transformer
	config      map[string]string
}

func (a *wasmSinkAdapter) Write(ctx context.Context, msg hermod.Message) error {
	// Convert map[string]string to map[string]any
	cfg := make(map[string]any)
	for k, v := range a.config {
		cfg[k] = v
	}
	_, err := a.transformer.Transform(ctx, msg, cfg)
	return err
}

func (a *wasmSinkAdapter) Ping(ctx context.Context) error {
	return nil
}

func (a *wasmSinkAdapter) Close() error {
	return nil
}

func CreateSource(cfg SourceConfig) (hermod.Source, error) {
	src, err := createSourceBase(cfg)
	if err != nil {
		return nil, err
	}
	return source.NewMetricsSource(src, cfg.ID, "", nil), nil
}

func createSourceBase(cfg SourceConfig) (hermod.Source, error) {
	cfg.Config = substituteConnectorEnv(cfg.Config)

	connString := BuildConnectionString(cfg.Config, cfg.Type)

	tables := []string{}
	if t, ok := cfg.Config["tables"]; ok && t != "" {
		tables = strings.Split(t, ",")
		for i, table := range tables {
			tables[i] = strings.TrimSpace(table)
		}
	}

	useCDC := hermod.SourceUsesCDC(cfg.Config)
	idField := cfg.Config["id_field"]
	pollInterval, _ := time.ParseDuration(cfg.Config["poll_interval"])

	var src hermod.Source
	var err error

	switch cfg.Type {
	case "postgres":
		pgSrc := sourcepostgres.NewPostgresSource(
			connString,
			cfg.Config["slot_name"],
			cfg.Config["publication_name"],
			tables,
			useCDC,
			cfg.Config["query"],
			pollInterval,
		)
		pgSrc.SetAcceptedGap(cfg.Config["gap_accepted_lsn"])
		// Off unless asked for. Turning it on by default would make every
		// existing workflow re-read its source tables the first time a slot was
		// recreated, which is the opposite of what an upgrade should do.
		pgSrc.SetInitialLoad(cfg.Config["initial_load"] == "true")
		// Workflows on one slot share its stream; this is how the stream
		// knows a workflow again when it stops and starts.
		pgSrc.SetSharedSlotMember(cfg.WorkflowID)
		src = pgSrc
	case "mssql":
		autoEnable := cfg.Config["auto_enable_cdc"] != "false"
		msSrc := mssql.NewMSSQLSource(connString, tables, autoEnable, useCDC)
		// Set when a person chose to continue past missing changes.
		msSrc.SetAcceptedGap(cfg.Config["gap_accepted_lsn"])
		src = msSrc
	case "mysql":
		mySrc := mysql.NewMySQLSource(connString, useCDC)
		mySrc.SetAcceptedGap(cfg.Config["gap_accepted_lsn"])
		mySrc.SetTables(tables...)
		// Off unless asked for, for the same reason as PostgreSQL above.
		mySrc.SetInitialLoad(cfg.Config["initial_load"] == "true")
		src = mySrc
	case "oracle":
		oraSrc := oracle.NewOracleSource(connString, tables, idField, pollInterval, useCDC)
		switch method := cfg.Config["cdc_method"]; method {
		case "", oracle.CDCMethodIncremental:
		case oracle.CDCMethodLogMiner:
			oraSrc.SetLogMiner(cfg.Config["pdb_name"], cfg.Config["initial_load"] == "true")
		default:
			return nil, fmt.Errorf("oracle: unknown cdc_method %q (want %q or %q)", method, oracle.CDCMethodIncremental, oracle.CDCMethodLogMiner)
		}
		// After SetLogMiner: only the LogMiner reader has a place to lose.
		oraSrc.SetAcceptedGap(cfg.Config["gap_accepted_lsn"])
		src = oraSrc
	case "db2":
		src = db2.NewDB2Source(connString, tables, idField, pollInterval, useCDC)
	case "mainframe":
		mfCfg := sourcemainframe.Config{
			Host:     cfg.Config["host"],
			Port:     80, // Default or parse from config
			User:     cfg.Config["user"],
			Password: cfg.Config["password"],
			Database: cfg.Config["database"],
			Schema:   cfg.Config["schema"],
			Table:    cfg.Config["table"],
			Type:     cfg.Config["type"],
			Interval: cfg.Config["interval"],
		}
		if p, ok := cfg.Config["port"]; ok {
			var port int
			fmt.Sscanf(p, "%d", &port)
			mfCfg.Port = port
		}
		src = sourcemainframe.NewSource(mfCfg, nil)
	case "mongodb":
		mgSrc := sourcemongodb.NewMongoDBSource(MongoURI(cfg.Config), cfg.Config["database"], cfg.Config["collection"], useCDC)
		mgSrc.SetAcceptedGap(cfg.Config["gap_accepted_lsn"])
		// Off unless asked for, for the same reason as PostgreSQL above.
		mgSrc.SetInitialLoad(cfg.Config["initial_load"] == "true")
		src = mgSrc
	case "mariadb":
		src = mariadb.NewMariaDBSource(connString, tables, idField, pollInterval, useCDC)
	case "cassandra":
		hosts := []string{"localhost"}
		if h, ok := cfg.Config["hosts"]; ok && h != "" {
			hosts = splitList(h)
		}
		src = sourcecassandra.NewCassandraSource(hosts, tables, idField, pollInterval, useCDC)
	case "yugabyte":
		src = yugabyte.NewYugabyteSource(connString, tables, idField, pollInterval, useCDC)
	case "scylladb":
		hosts := []string{"localhost"}
		if h, ok := cfg.Config["hosts"]; ok && h != "" {
			hosts = splitList(h)
		}
		src = sourcescylladb.NewScyllaDBSource(hosts, tables, idField, pollInterval, useCDC)
	case "clickhouse":
		src = sourceclickhouse.NewClickHouseSource(connString, tables, idField, pollInterval, useCDC)
	case "mqtt":
		return sourcemqtt.NewSource(cfg.Config)
	case "excel":
		// Excel Source (.xlsx only)
		headerRow := 0
		if v := cfg.Config["header_row"]; v != "" {
			fmt.Sscanf(v, "%d", &headerRow)
		}
		startRow := 0
		if v := cfg.Config["start_row"]; v != "" {
			fmt.Sscanf(v, "%d", &startRow)
		}
		batchSize := 0
		if v := cfg.Config["batch_size"]; v != "" {
			fmt.Sscanf(v, "%d", &batchSize)
		}
		basePath := cfg.Config["base_path"]
		if basePath == "" {
			basePath = cfg.Config["local_path"]
		}
		ex := sourceexcel.New(basePath, cfg.Config["pattern"], cfg.Config["sheet"], headerRow, startRow, batchSize)
		// Map additional backend config
		sourceType := strings.ToLower(cfg.Config["source_type"])
		ex.SourceType = sourceType
		switch sourceType {
		case "http":
			ex.URL = cfg.Config["url"]
			headers := make(map[string]string)
			if h, ok := cfg.Config["headers"]; ok && h != "" {
				pairs := strings.SplitSeq(h, ",")
				for pair := range pairs {
					kv := strings.SplitN(pair, ":", 2)
					if len(kv) == 2 {
						headers[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
					}
				}
			}
			ex.Headers = headers
		case "s3":
			ex.S3Region = cfg.Config["s3_region"]
			ex.S3Bucket = cfg.Config["s3_bucket"]
			ex.S3KeyPrefix = cfg.Config["s3_key"]
			ex.S3Endpoint = cfg.Config["s3_endpoint"]
			ex.S3AccessKey = cfg.Config["s3_access_key"]
			ex.S3SecretKey = cfg.Config["s3_secret_key"]
		}
		src = ex
	case "file":
		format := cfg.Config["format"]
		if format == "csv" {
			delimiter := ','
			if d, ok := cfg.Config["delimiter"]; ok && d != "" {
				delimiter = rune(d[0])
			}
			hasHeader := cfg.Config["has_header"] == "true"
			sourceType := cfg.Config["source_type"]
			switch sourceType {
			case "http":
				headers := make(map[string]string)
				if h, ok := cfg.Config["headers"]; ok && h != "" {
					pairs := strings.SplitSeq(h, ",")
					for pair := range pairs {
						kv := strings.SplitN(pair, ":", 2)
						if len(kv) == 2 {
							headers[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
						}
					}
				}
				src = sourcefile.NewHTTPCSVSource(cfg.Config["url"], delimiter, hasHeader, headers)
			case "s3":
				src = sourcefile.NewS3CSVSource(
					cfg.Config["s3_region"],
					cfg.Config["s3_bucket"],
					cfg.Config["s3_key"],
					cfg.Config["s3_endpoint"],
					cfg.Config["s3_access_key"],
					cfg.Config["s3_secret_key"],
					delimiter,
					hasHeader,
				)
			default:
				src = sourcefile.NewCSVSource(cfg.Config["file_path"], delimiter, hasHeader)
			}
		} else {
			// Generic file ingestion (raw payloads, multi-backend)
			poll, _ := time.ParseDuration(cfg.Config["poll_interval"])
			backend := strings.ToLower(cfg.Config["source_type"])
			gcfg := sourcefile.GenericConfig{
				PollInterval: poll,
				Format:       sourcefile.Format("raw"),
			}
			if f := strings.ToLower(cfg.Config["format"]); f != "" {
				gcfg.Format = sourcefile.Format(f)
			}
			gcfg.Pattern = cfg.Config["pattern"]
			gcfg.Recursive = cfg.Config["recursive"] == "true"
			// Row semantics, used by the parquet format: which table the rows
			// belong to, which column keys them, and which column carries the
			// CDC operation.
			gcfg.Table = cfg.Config["table"]
			gcfg.KeyField = cfg.Config["key_field"]
			gcfg.OpField = cfg.Config["op_field"]
			switch backend {
			case "local", "file":
				gcfg.Backend = sourcefile.BackendLocal
				if v := cfg.Config["local_path"]; v != "" {
					gcfg.LocalPath = v
				} else {
					gcfg.LocalPath = cfg.Config["file_path"]
				}
			case "http":
				gcfg.Backend = sourcefile.BackendHTTP
				gcfg.URL = cfg.Config["url"]
				headers := make(map[string]string)
				if h, ok := cfg.Config["headers"]; ok && h != "" {
					pairs := strings.SplitSeq(h, ",")
					for pair := range pairs {
						kv := strings.SplitN(pair, ":", 2)
						if len(kv) == 2 {
							headers[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
						}
					}
				}
				gcfg.Headers = headers
			case "ftp":
				// Allow SFTP override via explicit source_type or flag
				if cfg.Config["use_sftp"] == "true" {
					gcfg.Backend = sourcefile.BackendSFTP
				} else {
					gcfg.Backend = sourcefile.BackendFTP
				}
				host := cfg.Config["ftp_host"]
				port := cfg.Config["ftp_port"]
				if port == "" {
					port = "21"
				}
				gcfg.FTPAddr = fmt.Sprintf("%s:%s", host, port)
				gcfg.FTPUser = cfg.Config["ftp_user"]
				gcfg.FTPPass = cfg.Config["ftp_password"]
				gcfg.FTPRootDir = cfg.Config["ftp_root"]
			case "sftp":
				gcfg.Backend = sourcefile.BackendSFTP
				host := cfg.Config["ftp_host"]
				port := cfg.Config["ftp_port"]
				if port == "" {
					port = "22"
				}
				gcfg.FTPAddr = fmt.Sprintf("%s:%s", host, port)
				gcfg.FTPUser = cfg.Config["ftp_user"]
				gcfg.FTPPass = cfg.Config["ftp_password"]
				gcfg.FTPRootDir = cfg.Config["ftp_root"]
			case "s3":
				gcfg.Backend = sourcefile.BackendS3
				gcfg.S3Region = cfg.Config["s3_region"]
				gcfg.S3Bucket = cfg.Config["s3_bucket"]
				gcfg.S3Prefix = cfg.Config["s3_key"]
				gcfg.S3Endpoint = cfg.Config["s3_endpoint"]
				gcfg.S3AccessKey = cfg.Config["s3_access_key"]
				gcfg.S3SecretKey = cfg.Config["s3_secret_key"]
			default:
				gcfg.Backend = sourcefile.BackendLocal
				if v := cfg.Config["local_path"]; v != "" {
					gcfg.LocalPath = v
				} else {
					gcfg.LocalPath = cfg.Config["file_path"]
				}
			}
			src = sourcefile.NewGenericFileSource(gcfg)
		}
	case "sqlite":
		src = sourcesqlite.NewSQLiteSource(connString, tables, useCDC)
	case "kafka":
		brokers := splitList(cfg.Config["brokers"])
		ks := sourcekafka.NewKafkaSource(brokers, cfg.Config["topic"], cfg.Config["group_id"], cfg.Config["username"], cfg.Config["password"])
		dec, err := buildRecordDecoder(cfg.Config)
		if err != nil {
			return nil, err
		}
		if dec != nil {
			ks.SetDecoder(dec)
		}
		src = ks
	case "eventstore":
		driver := cfg.Config["driver"]
		dsn := cfg.Config["dsn"]
		if dsn == "" {
			dsn = BuildConnectionString(cfg.Config, driver)
		}
		db, err := sql.Open(driver, dsn)
		if err != nil {
			return nil, err
		}
		// Conservative pool defaults for event store connections
		db.SetMaxOpenConns(20)
		db.SetMaxIdleConns(10)
		db.SetConnMaxIdleTime(60 * time.Second)
		store, err := eventstore.NewSQLStore(db, driver)
		if err != nil {
			return nil, err
		}
		fromOffset, _ := strconv.ParseInt(cfg.Config["from_offset"], 10, 64)
		esSource := eventstore.NewEventStoreSource(store, fromOffset)
		if sid, ok := cfg.Config["stream_id"]; ok && sid != "" {
			esSource.SetStreamID(sid)
		}
		if pi, ok := cfg.Config["poll_interval"]; ok && pi != "" {
			if dur, err := time.ParseDuration(pi); err == nil {
				esSource.SetPollInterval(dur)
			}
		}
		src = esSource
	case "nats":
		src, err = sourcenats.NewNatsJetStreamSource(cfg.Config["url"], cfg.Config["subject"], cfg.Config["queue"], cfg.Config["durable_name"], cfg.Config["username"], cfg.Config["password"], cfg.Config["token"])
	case "redis":
		src = sourceredis.NewRedisSource(cfg.Config["addr"], cfg.Config["password"], cfg.Config["stream"], cfg.Config["group"])
	case "rabbitmq":
		src, err = sourcerabbitmq.NewRabbitMQStreamSource(connString, cfg.Config["stream_name"], cfg.Config["consumer_name"])
	case "rabbitmq_queue":
		src, err = sourcerabbitmq.NewRabbitMQQueueSource(connString, cfg.Config["queue_name"])
	case "webhook":
		src = webhook.NewWebhookSource(cfg.Config["path"])
	case "chat":
		// A chat source receives on its own path under /api/chat/, through the
		// same path registry as a webhook (internal/chat/transport/http).
		src = webhook.NewWebhookSource(cfg.Config["path"])
	case "graphql":
		src = sourcegraphql.NewGraphQLSource(cfg.Config["path"])
	case "grpc":
		src = grpcsource.NewGrpcSource(cfg.Config["path"])
	case "agent":
		// The devices of a hermod-agent connected to this process
		// (internal/agenthub).
		src, err = agentsource.New(agenthub.Default, agentsource.Config{
			AgentID: cfg.Config["agent_id"], Devices: agentsource.ParseDevices(cfg.Config["devices"]),
			Format: cfg.Config["format"], VHost: cfg.VHost,
		})
	case "zkteco_adms":
		// ZKTeco clocks pushing to the server's /iclock/ endpoint
		// (pkg/comm/source/zkteco).
		src, err = zktecosource.NewSource(zktecosource.Default, zktecosource.SourceConfig{
			Serials: zktecosource.ParseList(cfg.Config["serials"]), TimeZone: cfg.Config["time_zone"],
			Names: cfg.Config["names"] == "true", AllowFrom: zktecosource.ParseList(cfg.Config["allow_from"]),
		})
	case "form":
		src = sourceform.NewFormSource(cfg.Config["path"], nil) // Storage will be injected by Registry
	case "cron":
		cs := cron.NewCronSource(cfg.Config["schedule"], cfg.Config["payload"])
		if v := strings.TrimSpace(cfg.Config["max_run_duration"]); v != "" {
			d, perr := time.ParseDuration(v)
			if perr != nil || d <= 0 {
				return nil, fmt.Errorf("cron: max_run_duration %q is not a positive duration such as %q", v, "1h")
			}
			cs.SetMaxRunDuration(d)
		}
		src = cs
	case "sap":
		sapCfg := sourcesap.SourceConfig{
			Host:         cfg.Config["host"],
			Client:       cfg.Config["client"],
			Username:     cfg.Config["username"],
			Password:     cfg.Config["password"],
			Service:      cfg.Config["service"],
			Entity:       cfg.Config["entity"],
			PollInterval: cfg.Config["poll_interval"],
			Filter:       cfg.Config["filter"],
		}
		src = sourcesap.NewSource(sapCfg, nil)
	case "dynamics365":
		d365Cfg := sourcedynamics365.SourceConfig{
			Resource:     cfg.Config["resource"],
			TenantID:     cfg.Config["tenant_id"],
			ClientID:     cfg.Config["client_id"],
			ClientSecret: cfg.Config["client_secret"],
			Entity:       cfg.Config["entity"],
			PollInterval: cfg.Config["poll_interval"],
			Filter:       cfg.Config["filter"],
			IDField:      cfg.Config["id_field"],
		}
		src = sourcedynamics365.NewSource(d365Cfg, nil)
	case "http":
		headers := make(map[string]string)
		if h, ok := cfg.Config["headers"]; ok && h != "" {
			pairs := strings.SplitSeq(h, ",")
			for pair := range pairs {
				kv := strings.SplitN(pair, ":", 2)
				if len(kv) == 2 {
					headers[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
				}
			}
		}
		interval, _ := time.ParseDuration(cfg.Config["poll_interval"])
		src = sourcehttp.NewHTTPSource(
			cfg.Config["url"],
			cfg.Config["method"],
			headers,
			interval,
			cfg.Config["data_path"],
		)
	case "googlesheets":
		pollInterval, _ := time.ParseDuration(cfg.Config["poll_interval"])
		src = sourcegooglesheets.NewGoogleSheetsSource(
			cfg.Config["spreadsheet_id"],
			cfg.Config["range"],
			cfg.Config["credentials_json"],
			pollInterval,
		)
	case "metis":
		pageSize, _ := strconv.Atoi(cfg.Config["page_size"])
		scanPages, _ := strconv.Atoi(cfg.Config["scan_pages"])
		metisTimeout, _ := time.ParseDuration(cfg.Config["timeout"])
		src, err = sourcemetis.New(sourcemetis.Config{
			BaseURL:        cfg.Config["base_url"],
			Token:          cfg.Config["token"],
			Username:       cfg.Config["username"],
			Password:       cfg.Config["password"],
			OrganizationID: cfg.Config["organization_id"],
			ProjectID:      cfg.Config["project_id"],
			Stream:         sourcemetis.Stream(cfg.Config["stream"]),
			PollInterval:   pollInterval,
			PageSize:       pageSize,
			ScanPages:      scanPages,
			Timeout:        metisTimeout,
		})
	case "metis_task":
		metisTimeout, _ := time.ParseDuration(cfg.Config["timeout"])
		maxTasks, _ := strconv.Atoi(cfg.Config["max_tasks"])
		lockDuration, _ := time.ParseDuration(cfg.Config["lock_duration"])
		var outputFields []string
		if raw := strings.TrimSpace(cfg.Config["variable_fields"]); raw != "" {
			for part := range strings.SplitSeq(raw, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					outputFields = append(outputFields, trimmed)
				}
			}
		}
		src, err = sourcemetis.NewExternalTask(sourcemetis.ExternalTaskConfig{
			BaseURL:        cfg.Config["base_url"],
			Token:          cfg.Config["token"],
			Username:       cfg.Config["username"],
			Password:       cfg.Config["password"],
			OrganizationID: cfg.Config["organization_id"],
			Topic:          cfg.Config["topic"],
			WorkerID:       cfg.Config["worker_id"],
			MaxTasks:       maxTasks,
			LockDuration:   lockDuration,
			PollInterval:   pollInterval,
			VariableFields: outputFields,
			Timeout:        metisTimeout,
		})
	case "discord":
		src = sourcediscord.NewDiscordSource(
			cfg.Config["token"],
			cfg.Config["channel_id"],
			pollInterval,
		)
	case "slack":
		src = sourceslack.NewSlackSource(
			cfg.Config["token"],
			cfg.Config["channel_id"],
			pollInterval,
		)
	case "twitter":
		src = sourcetwitter.NewTwitterSource(
			cfg.Config["token"],
			cfg.Config["query"],
			pollInterval,
			cfg.Config["mode"],
		)
	case "facebook":
		src = sourcefacebook.NewFacebookSource(
			cfg.Config["access_token"],
			cfg.Config["page_id"],
			pollInterval,
			cfg.Config["mode"],
		)
	case "instagram":
		src = sourceinstagram.NewInstagramSource(
			cfg.Config["access_token"],
			cfg.Config["ig_user_id"],
			pollInterval,
			cfg.Config["mode"],
		)
	case "tiktok":
		src = sourcetiktok.NewTikTokSource(
			cfg.Config["access_token"],
			pollInterval,
			cfg.Config["mode"],
		)
	case "linkedin":
		src = sourcelinkedin.NewLinkedInSource(
			cfg.Config["access_token"],
			cfg.Config["person_urn"],
			pollInterval,
		)
	case "googleanalytics":
		pollInterval, _ := time.ParseDuration(cfg.Config["poll_interval"])
		src = googleanalytics.NewGoogleAnalyticsSource(
			cfg.Config["property_id"],
			cfg.Config["credentials_json"],
			cfg.Config["metrics"],
			cfg.Config["dimensions"],
			pollInterval,
		)
	case "firebase":
		pollInterval, _ := time.ParseDuration(cfg.Config["poll_interval"])
		src = firebase.NewFirebaseSource(
			cfg.Config["project_id"],
			cfg.Config["collection"],
			cfg.Config["credentials_json"],
			cfg.Config["timestamp_field"],
			pollInterval,
		)
	case "websocket":
		// Headers: "K:V,K2:V2"
		headers := make(map[string]string)
		if h, ok := cfg.Config["headers"]; ok && h != "" {
			pairs := strings.SplitSeq(h, ",")
			for pair := range pairs {
				kv := strings.SplitN(pair, ":", 2)
				if len(kv) == 2 {
					headers[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
				}
			}
		}
		var subprotocols []string
		if sp := strings.TrimSpace(cfg.Config["subprotocols"]); sp != "" {
			for p := range strings.SplitSeq(sp, ",") {
				if t := strings.TrimSpace(p); t != "" {
					subprotocols = append(subprotocols, t)
				}
			}
		}
		ct, _ := time.ParseDuration(cfg.Config["connect_timeout"])
		rt, _ := time.ParseDuration(cfg.Config["read_timeout"])
		hb, _ := time.ParseDuration(cfg.Config["heartbeat_interval"])
		rb, _ := time.ParseDuration(cfg.Config["reconnect_base"])
		rm, _ := time.ParseDuration(cfg.Config["reconnect_max"])
		var maxBytes int64
		if v := strings.TrimSpace(cfg.Config["max_message_bytes"]); v != "" {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				maxBytes = n
			}
		}
		src = sourcews.New(
			cfg.Config["url"],
			headers,
			subprotocols,
			ct,
			rt,
			hb,
			rb,
			rm,
			maxBytes,
		)
		// Optional TLS configuration for WS client
		if tlsCfg, pin := buildWSTLSConfig(cfg.Config); tlsCfg != nil {
			if ws, ok := src.(interface{ SetTLSConfig(*tls.Config, string) }); ok {
				ws.SetTLSConfig(tlsCfg, pin)
			}
		}
		// response_mode: sync makes the source answer each frame it reads.
		if ws, ok := src.(interface{ SetResponse(bool, time.Duration) }); ok {
			ws.SetResponse(reply.ModeOf(cfg.Config))
		}
	default:
		return nil, fmt.Errorf("unsupported source type: %s", cfg.Type)
	}

	if err != nil {
		return nil, err
	}

	if src != nil && cfg.State != nil {
		if s, ok := src.(hermod.Stateful); ok {
			s.SetState(cfg.State)
		}
	}

	return src, nil
}

// chatBotToken reads a bot token from either name it is stored under.
//
// The Telegram form writes bot_token and this read token, so the token typed
// into the form reached the sink as "" and every message went to a bot URL with
// no bot in it. The bare name is still read: it is what an imported bundle and
// the Discord and Slack forms carry.
func chatBotToken(cfg hermod.StringMap) string {
	if v := cfg["bot_token"]; v != "" {
		return v
	}
	return cfg["token"]
}

// smtpTemplateS3Config reads the S3 location of an SMTP sink's body template.
//
// The form writes template_s3_* (SMTPSinkConfig.tsx) and this read s3_*, so a
// template location typed into the S3 tab arrived here as an empty config: the
// sink then asked S3 for bucket "" and key "", and the tab looked broken for
// no stated reason. The bare names are still read, because a bundle imported
// or a sink posted against them is a config that exists.
func smtpTemplateS3Config(cfg hermod.StringMap) gsmail.S3Config {
	pick := func(name string) string {
		if v := cfg["template_"+name]; v != "" {
			return v
		}
		return cfg[name]
	}
	return gsmail.S3Config{
		Region:    pick("s3_region"),
		Bucket:    pick("s3_bucket"),
		Key:       pick("s3_key"),
		Endpoint:  pick("s3_endpoint"),
		AccessKey: pick("s3_access_key"),
		SecretKey: pick("s3_secret_key"),
	}
}

func CreateSink(cfg SinkConfig) (hermod.Sink, error) {
	snk, err := createSinkBase(cfg)
	if err != nil {
		return nil, err
	}
	// Wrap with tracing and retry decorators
	decorated := sink.NewTracingSink(snk, cfg.ID)
	return sink.NewRetrySink(decorated, 3, 100*time.Millisecond, nil), nil
}

// CreateMLDatasetSink builds a Collect Dataset sink on the ML worker w, with
// the decorators CreateSink puts on every sink. The registry builds it here
// rather than through CreateSink so the sink reaches the worker training uses.
func CreateMLDatasetSink(cfg SinkConfig, w *worker.Client) (hermod.Sink, error) {
	snk, err := newMLDatasetSink(cfg, w)
	if err != nil {
		return nil, err
	}
	decorated := sink.NewTracingSink(snk, cfg.ID)
	return sink.NewRetrySink(decorated, 3, 100*time.Millisecond, nil), nil
}

func newMLDatasetSink(cfg SinkConfig, w *worker.Client) (hermod.Sink, error) {
	if w == nil {
		// A nil *worker.Client would make a non-nil Appender.
		return mldataset.New(cfg.Config, cfg.VHost, nil)
	}
	return mldataset.New(cfg.Config, cfg.VHost, w)
}

// CreateSinkForTransactionGroup builds a sink for membership of a transactional
// group, without the tracing and retry decorators.
//
// Two reasons, and either alone would be enough.
//
// The decorators forward Write, WriteBatch and the discovery calls, but not
// Begin, Commit, Prepare or CommitPrepared. A decorated sink therefore does not
// satisfy hermod.TwoPhaseCommit, and a group refuses to start when a member does
// not — so every group built through the registry failed at startup, while the
// tests that construct sinks directly passed.
//
// The second reason is why forwarding them through the decorators would be the
// wrong fix. Retrying a failed Write inside a prepared transaction is not a
// retry of an idempotent operation: the transaction may already be aborted, and
// a write that did land would be applied twice within the same prepared
// transaction. Failure handling for a group belongs to the coordinator, which
// rolls every participant back together. A member that quietly retried
// underneath it would be making that decision on its own.
func CreateSinkForTransactionGroup(cfg SinkConfig) (hermod.Sink, error) {
	return createSinkBase(cfg)
}

// CreateSinkForPreview builds a sink without the tracing and retry decorators,
// for a caller that renders a sink's templates rather than writes through it.
// The decorators wrap the sink in a type the caller cannot look inside, and a
// preview never sends, so neither of them is wanted.
func CreateSinkForPreview(cfg SinkConfig) (hermod.Sink, error) {
	return createSinkBase(cfg)
}

// PreviewFCMMessage reports what an FCM sink stored as cfg would send for msg.
//
// It does not go through CreateSinkForPreview: building the sink itself needs
// the service account, and a preview authenticates to nothing. What it shares
// with the worker's path is everything that shapes the message — the config
// parser and the formatter — so the size it reports is the size a run sends.
func PreviewFCMMessage(cfg SinkConfig, msg hermod.Message) (sinkfcm.Preview, error) {
	fcmCfg, err := sinkfcm.FromMap(cfg.Config)
	if err != nil {
		return sinkfcm.Preview{}, err
	}
	// The one formatter that is built by connecting to something. Refused
	// rather than built: whoever can edit a sink would otherwise be able to
	// point the server at an address of their choosing by asking for a preview.
	if cfg.Config["format"] == "schema_registry" {
		return sinkfcm.Preview{}, errors.New("a sink formatted through a schema registry cannot be previewed; the registry is only contacted when the workflow runs")
	}
	fmttr, err := buildFormatter(cfg.Config)
	if err != nil {
		return sinkfcm.Preview{}, err
	}
	fcmCfg.Formatter = fmttr
	return sinkfcm.PreviewMessage(fcmCfg, msg)
}

// CreateFCMSink builds the FCM sink a stored configuration describes, without
// the tracing and retry decorators CreateSink wraps it in. It is for the editor's
// test send, which needs the sink's own SendTest; the decorators forward Write
// and the discovery calls, not that. Secrets must already be resolved.
func CreateFCMSink(cfg SinkConfig) (*sinkfcm.Sink, error) {
	fcmCfg, err := sinkfcm.FromMap(cfg.Config)
	if err != nil {
		return nil, err
	}
	fmttr, err := buildFormatter(cfg.Config)
	if err != nil {
		return nil, err
	}
	fcmCfg.Formatter = fmttr
	return sinkfcm.New(fcmCfg)
}

// buildFormatter selects a sink's serialiser from its stored config.
//
// A nil formatter is a valid result and means "publish the raw payload bytes",
// which is what a sink with no format set has always done. Only an explicitly
// named format that cannot be built is an error.
func buildFormatter(cfg hermod.StringMap) (hermod.Formatter, error) {
	switch cfg["format"] {
	case "payload":
		f := jsonfmt.NewJSONFormatter()
		f.SetMode(jsonfmt.ModePayload)
		return f, nil

	case "cdc", "json":
		return jsonfmt.NewJSONFormatter(), nil

	case "schema_registry":
		return buildSchemaRegistryFormatter(cfg)
	}

	// No format, or one this build does not know: raw payload bytes, as before.
	return nil, nil
}

// buildRecordDecoder builds a Confluent-framed record decoder from a source's
// stored config, or nil when the source is not configured for one.
//
// nil is the important case: every Kafka source that predates this reads JSON
// or raw bytes, and attaching a decoder to one would turn its first record into
// an error. Only an explicit format=schema_registry opts in.
func buildRecordDecoder(cfg hermod.StringMap) (*srclient.Decoder, error) {
	if cfg["format"] != "schema_registry" {
		return nil, nil
	}

	url := strings.TrimSpace(cfg["schema_registry_url"])
	if url == "" {
		return nil, errors.New("source format=schema_registry: schema_registry_url is required")
	}

	client, err := srclient.NewClient(srclient.Config{
		BaseURL:  url,
		Username: cfg["schema_registry_username"],
		Password: cfg["schema_registry_password"],
	})
	if err != nil {
		return nil, fmt.Errorf("source format=schema_registry: %w", err)
	}

	var opts []srclient.DecoderOption
	if n, err := strconv.Atoi(strings.TrimSpace(cfg["schema_registry_max_collection"])); err == nil && n > 0 {
		opts = append(opts, srclient.WithMaxCollection(n))
	}
	if n, err := strconv.Atoi(strings.TrimSpace(cfg["schema_registry_max_bytes"])); err == nil && n > 0 {
		opts = append(opts, srclient.WithMaxBytes(n))
	}

	return srclient.NewDecoder(client, opts...), nil
}

// buildSchemaRegistryFormatter builds the Confluent-framing formatter.
//
// Everything is validated here rather than on the first message: a sink that
// starts and then fails every record reads as a broken destination, where a
// refusal at build time names the typo.
func buildSchemaRegistryFormatter(cfg hermod.StringMap) (hermod.Formatter, error) {
	url := strings.TrimSpace(cfg["schema_registry_url"])
	if url == "" {
		return nil, errors.New("sink format=schema_registry: schema_registry_url is required")
	}
	subject := strings.TrimSpace(cfg["schema_registry_subject"])
	if subject == "" {
		return nil, errors.New("sink format=schema_registry: schema_registry_subject is required " +
			"(Confluent's default naming makes this \"<topic>-value\")")
	}
	schema := strings.TrimSpace(cfg["schema_registry_schema"])
	if schema == "" {
		return nil, errors.New("sink format=schema_registry: schema_registry_schema is required")
	}

	client, err := srclient.NewClient(srclient.Config{
		BaseURL:  url,
		Username: cfg["schema_registry_username"],
		Password: cfg["schema_registry_password"],
	})
	if err != nil {
		return nil, fmt.Errorf("sink format=schema_registry: %w", err)
	}

	typ := srformat.Avro
	if t := strings.TrimSpace(cfg["schema_registry_type"]); t != "" {
		typ = srformat.Type(strings.ToUpper(t))
	}

	f, err := srformat.New(srformat.Config{
		Client:  client,
		Subject: subject,
		Schema:  schema,
		Type:    typ,
	})
	if err != nil {
		return nil, fmt.Errorf("sink format=schema_registry: %w", err)
	}
	return f, nil
}

func createSinkBase(cfg SinkConfig) (hermod.Sink, error) {
	cfg.Config = substituteConnectorEnv(cfg.Config)

	fmttr, err := buildFormatter(cfg.Config)
	if err != nil {
		return nil, err
	}

	switch cfg.Type {
	case "nats":
		return sinknats.NewNatsJetStreamSink(cfg.Config["url"], cfg.Config["subject"], cfg.Config["username"], cfg.Config["password"], cfg.Config["token"], fmttr)
	case "mqtt":
		return sinkmqtt.New(cfg.Config, fmttr)
	case "rabbitmq":
		return sinkrabbitmq.NewRabbitMQStreamSink(BuildConnectionString(cfg.Config, cfg.Type), cfg.Config["stream_name"], fmttr)
	case "rabbitmq_queue":
		settings, err := sinkrabbitmq.ParseQueueSinkSettings(func(k string) string { return cfg.Config[k] })
		if err != nil {
			return nil, err
		}
		return sinkrabbitmq.NewRabbitMQQueueSinkWithSettings(BuildConnectionString(cfg.Config, cfg.Type), settings, fmttr)
	case "redis":
		return sinkredis.New(cfg.Config, fmttr)
	case "redis_set":
		return sinkredisset.New(cfg.Config, fmttr)
	case "file":
		return file.NewFileSink(cfg.Config["filename"], fmttr)
	case "agent":
		// A command saved on a hermod-agent device (internal/agenthub).
		return agentsink.New(agenthub.Default, agentsink.Config{
			AgentID: cfg.Config["agent_id"], DeviceID: cfg.Config["device_id"], Command: cfg.Config["command"], VHost: cfg.VHost,
		})
	case "kafka":
		brokers := splitList(cfg.Config["brokers"])
		// transactional_id makes every batch one Kafka transaction, with the
		// source consumer group's offsets committed inside it.
		if txnID := strings.TrimSpace(cfg.Config["transactional_id"]); txnID != "" {
			return sinkkafka.NewTransactionalKafkaSink(brokers, cfg.Config["topic"], cfg.Config["username"], cfg.Config["password"], txnID, fmttr), nil
		}
		return sinkkafka.NewKafkaSink(brokers, cfg.Config["topic"], cfg.Config["username"], cfg.Config["password"], fmttr), nil
	case "postgres", "yugabyte":
		mappings, _ := sqlutil.ParseColumnMappings(cfg.Config["column_mappings"])
		useExisting := cfg.Config["use_existing_table"] == "true"
		truncateTable := cfg.Config["truncate_table"] == "true"
		syncColumns := cfg.Config["sync_columns"] == "true"
		return sinkpostgres.NewPostgresSink(BuildConnectionString(cfg.Config, cfg.Type), cfg.Config["table"], mappings, useExisting, cfg.Config["delete_strategy"], cfg.Config["soft_delete_column"], cfg.Config["soft_delete_value"], cfg.Config["operation_mode"], truncateTable, syncColumns), nil
	case "mssql":
		mappings, _ := sqlutil.ParseColumnMappings(cfg.Config["column_mappings"])
		useExisting := cfg.Config["use_existing_table"] == "true"
		truncateTable := cfg.Config["truncate_table"] == "true"
		syncColumns := cfg.Config["sync_columns"] == "true"
		return sinkmssql.NewMSSQLSink(BuildConnectionString(cfg.Config, cfg.Type), cfg.Config["table"], mappings, useExisting, cfg.Config["delete_strategy"], cfg.Config["soft_delete_column"], cfg.Config["soft_delete_value"], cfg.Config["operation_mode"], truncateTable, syncColumns), nil
	case "oracle":
		mappings, _ := sqlutil.ParseColumnMappings(cfg.Config["column_mappings"])
		useExisting := cfg.Config["use_existing_table"] == "true"
		truncateTable := cfg.Config["truncate_table"] == "true"
		syncColumns := cfg.Config["sync_columns"] == "true"
		return sinkoracle.NewOracleSink(BuildConnectionString(cfg.Config, cfg.Type), cfg.Config["table"], mappings, useExisting, cfg.Config["delete_strategy"], cfg.Config["soft_delete_column"], cfg.Config["soft_delete_value"], cfg.Config["operation_mode"], truncateTable, syncColumns), nil
	case "pgvector":
		connString := BuildConnectionString(cfg.Config, "postgres")
		mappings, _ := sqlutil.ParseColumnMappings(cfg.Config["column_mappings"])
		useExisting := cfg.Config["use_existing_table"] == "true"
		return pgvector.NewSink(
			connString,
			cfg.Config["table"],
			cfg.Config["vector_column"],
			cfg.Config["id_column"],
			cfg.Config["metadata_column"],
			mappings,
			useExisting,
			cfg.Config["delete_strategy"],
			cfg.Config["soft_delete_column"],
			cfg.Config["soft_delete_value"],
		), nil
	case "mysql", "mariadb":
		mappings, _ := sqlutil.ParseColumnMappings(cfg.Config["column_mappings"])
		useExisting := cfg.Config["use_existing_table"] == "true"
		truncateTable := cfg.Config["truncate_table"] == "true"
		syncColumns := cfg.Config["sync_columns"] == "true"
		return sinkmysql.NewMySQLSink(BuildConnectionString(cfg.Config, cfg.Type), cfg.Config["table"], mappings, useExisting, cfg.Config["delete_strategy"], cfg.Config["soft_delete_column"], cfg.Config["soft_delete_value"], cfg.Config["operation_mode"], truncateTable, syncColumns), nil
	case "sqlite":
		mappings, _ := sqlutil.ParseColumnMappings(cfg.Config["column_mappings"])
		useExisting := cfg.Config["use_existing_table"] == "true"
		truncateTable := cfg.Config["truncate_table"] == "true"
		syncColumns := cfg.Config["sync_columns"] == "true"
		return sinksqlite.NewSQLiteSink(BuildConnectionString(cfg.Config, cfg.Type), cfg.Config["table"], mappings, useExisting, cfg.Config["delete_strategy"], cfg.Config["soft_delete_column"], cfg.Config["soft_delete_value"], cfg.Config["operation_mode"], truncateTable, syncColumns), nil
	case "txsql":
		return newTxSQLSink(cfg.Config)
	case "eventstore":
		driver := cfg.Config["driver"]
		dsn := cfg.Config["dsn"]
		if dsn == "" {
			dsn = BuildConnectionString(cfg.Config, driver)
		}
		db, err := sql.Open(driver, dsn)
		if err != nil {
			return nil, err
		}
		store, err := eventstore.NewSQLStore(db, driver)
		if err != nil {
			return nil, err
		}
		store.SetTemplates(cfg.Config["stream_id_tpl"], cfg.Config["event_type_tpl"])
		return store, nil
	case "clickhouse":
		mappings, _ := sqlutil.ParseColumnMappings(cfg.Config["column_mappings"])
		useExisting := cfg.Config["use_existing_table"] == "true"
		truncateTable := cfg.Config["truncate_table"] == "true"
		syncColumns := cfg.Config["sync_columns"] == "true"
		return sinkclickhouse.NewClickHouseSink(cfg.Config["addr"], cfg.Config["database"], cfg.Config["table"], mappings, useExisting, cfg.Config["delete_strategy"], cfg.Config["soft_delete_column"], cfg.Config["soft_delete_value"], cfg.Config["operation_mode"], truncateTable, syncColumns), nil
	case "cassandra":
		mappings, _ := sqlutil.ParseColumnMappings(cfg.Config["column_mappings"])
		useExisting := cfg.Config["use_existing_table"] == "true"
		truncateTable := cfg.Config["truncate_table"] == "true"
		syncColumns := cfg.Config["sync_columns"] == "true"
		hosts := splitList(cfg.Config["hosts"])
		return sinkcassandra.NewCassandraSink(hosts, cfg.Config["keyspace"], cfg.Config["table"], mappings, useExisting, cfg.Config["delete_strategy"], cfg.Config["soft_delete_column"], cfg.Config["soft_delete_value"], cfg.Config["operation_mode"], truncateTable, syncColumns), nil
	case "mongodb":
		mappings, _ := sqlutil.ParseColumnMappings(cfg.Config["column_mappings"])
		return sinkmongodb.NewMongoDBSink(cfg.Config["uri"], cfg.Config["database"], cfg.Config["table"], mappings, cfg.Config["delete_strategy"], cfg.Config["soft_delete_column"], cfg.Config["soft_delete_value"], cfg.Config["operation_mode"]), nil
	case "milvus":
		return newMilvusSink(cfg.Config), nil
	case "pinecone":
		return newPineconeSink(cfg.Config)
	case "snowflake":
		mappings, _ := sqlutil.ParseColumnMappings(cfg.Config["column_mappings"])
		useExisting := cfg.Config["use_existing_table"] == "true"
		truncateTable := cfg.Config["truncate_table"] == "true"
		syncColumns := cfg.Config["sync_columns"] == "true"
		return snowflake.NewSink(cfg.Config["connection_string"], fmttr, cfg.Config["table"], mappings, useExisting, cfg.Config["delete_strategy"], cfg.Config["soft_delete_column"], cfg.Config["soft_delete_value"], cfg.Config["operation_mode"], truncateTable, syncColumns), nil
	case "wasm":
		t, ok := transformer.Get("wasm")
		if !ok {
			return nil, errors.New("wasm transformer not registered")
		}
		return &wasmSinkAdapter{
			transformer: t,
			config:      cfg.Config,
		}, nil
	case "sap":
		sapCfg := sinksap.Config{
			Host:     cfg.Config["host"],
			Client:   cfg.Config["client"],
			Protocol: cfg.Config["protocol"],
			BAPIName: cfg.Config["bapi_name"],
			IDOCName: cfg.Config["idoc_name"],
			Username: cfg.Config["username"],
			Password: cfg.Config["password"],
			Service:  cfg.Config["service"],
			Entity:   cfg.Config["entity"],
		}
		return sinksap.NewSink(sapCfg, nil), nil
	case "dynamics365":
		d365Cfg := sinkdynamics365.Config{
			Resource:     cfg.Config["resource"],
			TenantID:     cfg.Config["tenant_id"],
			ClientID:     cfg.Config["client_id"],
			ClientSecret: cfg.Config["client_secret"],
			Entity:       cfg.Config["entity"],
			Operation:    cfg.Config["operation"],
			ExternalID:   cfg.Config["external_id"],
		}
		return sinkdynamics365.NewSink(d365Cfg, nil), nil
	case "salesforce":
		return salesforce.NewSalesforceSink(
			cfg.Config["client_id"],
			cfg.Config["client_secret"],
			cfg.Config["username"],
			cfg.Config["password"],
			cfg.Config["security_token"],
			cfg.Config["object"],
			cfg.Config["operation"],
			cfg.Config["external_id"],
		), nil
	case "servicenow":
		return servicenow.NewSink(servicenow.Config{
			InstanceURL: cfg.Config["instance_url"],
			Username:    cfg.Config["username"],
			Password:    cfg.Config["password"],
			Table:       cfg.Config["table"],
		}), nil
	case "elasticsearch":
		addresses := splitList(cfg.Config["addresses"])
		return elasticsearch.NewElasticsearchSink(
			addresses,
			cfg.Config["username"],
			cfg.Config["password"],
			cfg.Config["api_key"],
			cfg.Config["index"],
			fmttr,
		)
	case "pulsar":
		return pulsar.NewPulsarSink(cfg.Config["url"], cfg.Config["topic"], cfg.Config["token"], fmttr)
	case "kinesis":
		return kinesis.NewKinesisSink(cfg.Config["region"], cfg.Config["stream_name"], cfg.Config["access_key"], cfg.Config["secret_key"], fmttr)
	case "s3":
		return s3.NewS3Sink(
			context.Background(),
			cfg.Config["region"],
			cfg.Config["bucket"],
			cfg.Config["key_prefix"],
			cfg.Config["access_key"],
			cfg.Config["secret_key"],
			cfg.Config["endpoint"],
			fmttr,
			cfg.Config["suffix"],
			cfg.Config["content_type"],
			// Off by default: the timestamped key is what an archive wants, and
			// turning this on for an existing sink would change where every
			// object lands. Set it when the bucket should hold one object per
			// record rather than one per delivery.
			cfg.Config["idempotent_key"] == "true",
		)
	case "s3-parquet":
		parallelizer, _ := strconv.ParseInt(cfg.Config["parallelizer"], 10, 64)
		return s3parquet.NewS3ParquetSink(
			context.Background(),
			cfg.Config["region"],
			cfg.Config["bucket"],
			cfg.Config["key_prefix"],
			cfg.Config["access_key"],
			cfg.Config["secret_key"],
			cfg.Config["endpoint"],
			cfg.Config["schema"],
			cfg.Config["operation_field"],
			parallelizer,
		)
	case "ftp":
		// Defaults
		port, _ := strconv.Atoi(cfg.Config["port"])
		if port == 0 {
			port = 21
		}
		tls := cfg.Config["tls"] == "true"
		mkdirs := cfg.Config["mkdirs"] != "false"
		timeout := 30 * time.Second
		if t, ok := cfg.Config["timeout"]; ok && t != "" {
			if d, err := time.ParseDuration(t); err == nil {
				timeout = d
			}
		}
		sink, err := sinkftp.NewFTPSink(
			cfg.Config["host"],
			port,
			cfg.Config["username"],
			cfg.Config["password"],
			tls,
			timeout,
			cfg.Config["root_dir"],
			cfg.Config["path_template"],
			cfg.Config["filename_template"],
			cfg.Config["write_mode"],
			mkdirs,
			fmttr,
		)
		if err != nil {
			return nil, err
		}
		if cfg.Config["insecure_skip_verify"] == "true" {
			sink.SetInsecureSkipVerify(true)
		}
		return sink, nil
	case "pubsub":
		return pubsub.NewPubSubSink(cfg.Config["project_id"], cfg.Config["topic_id"], cfg.Config["credentials_json"], fmttr)
	case "http":
		headers := make(map[string]string)
		if h, ok := cfg.Config["headers"]; ok && h != "" {
			pairs := strings.SplitSeq(h, ",")
			for pair := range pairs {
				kv := strings.SplitN(pair, ":", 2)
				if len(kv) == 2 {
					headers[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
				}
			}
		}
		sink := sinkhttp.NewHttpSink(cfg.Config["url"], fmttr, headers)
		if algo := cfg.Config["compression"]; algo != "" {
			if comp, err := compression.NewCompressor(compression.Algorithm(algo)); err == nil {
				sink.SetCompressor(comp)
			}
		}
		// Same key and parsing as the FTP sink. The default lives in the sink;
		// this only overrides it.
		if t, ok := cfg.Config["timeout"]; ok && t != "" {
			if d, err := time.ParseDuration(t); err == nil {
				sink.SetTimeout(d)
			}
		}
		return sink, nil
	case "websocket":
		headers := make(map[string]string)
		if h, ok := cfg.Config["headers"]; ok && h != "" {
			pairs := strings.SplitSeq(h, ",")
			for pair := range pairs {
				kv := strings.SplitN(pair, ":", 2)
				if len(kv) == 2 {
					headers[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
				}
			}
		}
		var subprotocols []string
		if sp := strings.TrimSpace(cfg.Config["subprotocols"]); sp != "" {
			for p := range strings.SplitSeq(sp, ",") {
				if t := strings.TrimSpace(p); t != "" {
					subprotocols = append(subprotocols, t)
				}
			}
		}
		ct, _ := time.ParseDuration(cfg.Config["connect_timeout"])
		wt, _ := time.ParseDuration(cfg.Config["write_timeout"])
		hb, _ := time.ParseDuration(cfg.Config["heartbeat_interval"])
		requireAck := cfg.Config["require_ack"] == "true"
		s := sinkws.New(
			cfg.Config["url"],
			headers,
			subprotocols,
			ct,
			wt,
			hb,
			requireAck,
			fmttr,
		)
		if tlsCfg, pin := buildWSTLSConfig(cfg.Config); tlsCfg != nil {
			s.SetTLSConfig(tlsCfg, pin)
		}
		return s, nil
	case "stdout":
		return stdout.NewStdoutSink(fmttr), nil
	case "ml_dataset":
		// Built here for callers outside the registry, such as the sink
		// health check, on the worker in force: the environment's, or the one
		// saved from the console.
		w, _ := worker.Default.Current()
		return newMLDatasetSink(cfg, w)
	case "sse":
		stream := cfg.Config["stream"]
		s := sse.NewSSESink(stream, fmttr)
		if token := cfg.Config["auth_token"]; token != "" {
			var origins []string
			if o := cfg.Config["allowed_origins"]; o != "" {
				origins = strings.Split(o, ",")
				for i := range origins {
					origins[i] = strings.TrimSpace(origins[i])
				}
			}
			s.WithSecurity(token, origins)
		}
		return s, nil
	case "smtp":
		port, _ := strconv.Atoi(cfg.Config["port"])
		ssl := cfg.Config["ssl"] == "true"
		to := splitList(cfg.Config["to"])
		s3Config := smtpTemplateS3Config(cfg.Config)
		s := smtp.NewSmtpSink(
			cfg.Config["host"],
			port,
			cfg.Config["username"],
			cfg.Config["password"],
			ssl,
			cfg.Config["from"],
			to,
			cfg.Config["subject"],
			fmttr,
			cfg.Config["template_source"],
			cfg.Config["template"],
			cfg.Config["template_url"],
			s3Config,
			cfg.Config["outlook_compatible"] == "true",
		)

		// Wire insecure skip verify
		if cfg.Config["insecure_skip_verify"] == "true" {
			s.SetInsecureSkipVerify(true)
		}

		// Wire connection pool settings
		if cfg.Config["enable_pool"] == "true" {
			poolCfg := gsmailSmtp.PoolConfig{}
			if val := cfg.Config["pool_max_idle"]; val != "" {
				if i, err := strconv.Atoi(val); err == nil {
					poolCfg.MaxIdle = i
				}
			}
			if val := cfg.Config["pool_max_open"]; val != "" {
				if i, err := strconv.Atoi(val); err == nil {
					poolCfg.MaxOpen = i
				}
			}
			if val := cfg.Config["pool_idle_timeout"]; val != "" {
				if d, err := time.ParseDuration(val); err == nil {
					poolCfg.IdleTimeout = d
				}
			}
			s.SetPoolConfig(poolCfg)
		}

		// Wire retry settings if provided
		if maxRetriesStr := cfg.Config["retry_max"]; maxRetriesStr != "" {
			if maxRetries, err := strconv.Atoi(maxRetriesStr); err == nil {
				retryCfg := gsmail.RetryConfig{
					MaxRetries: maxRetries,
				}
				if initIntervalStr := cfg.Config["retry_initial_interval"]; initIntervalStr != "" {
					if d, err := time.ParseDuration(initIntervalStr); err == nil {
						retryCfg.InitialInterval = d
					}
				}
				if maxIntervalStr := cfg.Config["retry_max_interval"]; maxIntervalStr != "" {
					if d, err := time.ParseDuration(maxIntervalStr); err == nil {
						retryCfg.MaxInterval = d
					}
				}
				if multiplierStr := cfg.Config["retry_multiplier"]; multiplierStr != "" {
					if f, err := strconv.ParseFloat(multiplierStr, 64); err == nil {
						retryCfg.Multiplier = f
					}
				}
				s.SetRetryConfig(retryCfg)
			}
		}

		// Wire idempotency settings if enabled
		if cfg.Config["enable_idempotency"] == "true" {
			store, err := newSinkIdempotencyStore(cfg.Config, "smtp_idempotency")
			if err != nil {
				return nil, err
			}
			s.EnableIdempotency(true)
			s.SetIdempotencyStore(sinkIdemAdapter{s: store})
			s.SetIdempotencyKeyTemplate(cfg.Config["idempotency_key_template"])
			startIdempotencyTTLSweep(store, cfg.Config["idempotency_ttl"])
		}

		return s, nil
	case "panmail":
		split := func(key string) []string {
			raw := strings.TrimSpace(cfg.Config[key])
			if raw == "" {
				return nil
			}
			out := make([]string, 0, 2)
			for part := range strings.SplitSeq(raw, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					out = append(out, trimmed)
				}
			}
			return out
		}

		retries, _ := strconv.Atoi(cfg.Config["rate_limit_retries"])
		transportRetries, _ := strconv.Atoi(cfg.Config["transport_retries"])
		timeout, _ := time.ParseDuration(cfg.Config["timeout"])

		push, whatsApp := panmailChannelConfig(cfg.Config, split)

		s, err := sinkpanmail.New(sinkpanmail.Config{
			Channel:          sinkpanmail.Channel(cfg.Config["channel"]),
			Push:             push,
			WhatsApp:         whatsApp,
			Telegram:         panmailTelegramConfig(cfg.Config, split),
			MetadataJSON:     cfg.Config["metadata_json"],
			BaseURL:          cfg.Config["base_url"],
			APIKey:           cfg.Config["api_key"],
			ProviderID:       cfg.Config["provider_id"],
			From:             cfg.Config["from"],
			To:               split("to"),
			Cc:               split("cc"),
			Bcc:              split("bcc"),
			Subject:          cfg.Config["subject"],
			HTML:             cfg.Config["html"],
			Text:             cfg.Config["text"],
			TemplateID:       cfg.Config["template_id"],
			AllowedHosts:     split("allowed_hosts"),
			RateLimitRetries: retries,
			TransportRetries: transportRetries,
			Timeout:          timeout,
		}, fmttr)
		if err != nil {
			return nil, err
		}

		// Worth turning on for this sink more than most: a send whose outcome is
		// unknown is the one case the sink cannot make safe on its own, and the
		// claim is what stops Hermod's retry mailing the recipient twice.
		if cfg.Config["enable_idempotency"] == "true" {
			store, err := newSinkIdempotencyStore(cfg.Config, "panmail_idempotency")
			if err != nil {
				return nil, err
			}
			s.EnableIdempotency(true)
			s.SetIdempotencyStore(sinkIdemAdapter{s: store})
			s.SetIdempotencyKeyTemplate(cfg.Config["idempotency_key_template"])
			startIdempotencyTTLSweep(store, cfg.Config["idempotency_ttl"])
		}
		return s, nil
	case "metis":
		metisTimeout, _ := time.ParseDuration(cfg.Config["timeout"])
		var variableFields []string
		if raw := strings.TrimSpace(cfg.Config["variable_fields"]); raw != "" {
			for part := range strings.SplitSeq(raw, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					variableFields = append(variableFields, trimmed)
				}
			}
		}

		s, err := sinkmetis.New(sinkmetis.Config{
			BaseURL:        cfg.Config["base_url"],
			Token:          cfg.Config["token"],
			Username:       cfg.Config["username"],
			Password:       cfg.Config["password"],
			OrganizationID: cfg.Config["organization_id"],
			ProjectID:      cfg.Config["project_id"],
			Action:         sinkmetis.Action(cfg.Config["action"]),
			DefinitionKey:  cfg.Config["definition_key"],
			MessageName:    cfg.Config["message_name"],
			CorrelationKey: cfg.Config["correlation_key"],
			SignalName:     cfg.Config["signal_name"],
			VariableFields: variableFields,
			Timeout:        metisTimeout,
		}, fmttr)
		if err != nil {
			return nil, err
		}

		// Worth turning on here for the same reason as panmail: starting a
		// process is not idempotent, and a retry after a timeout is a second
		// instance of somebody's business process. The claim is what stops it.
		if cfg.Config["enable_idempotency"] == "true" {
			store, err := newSinkIdempotencyStore(cfg.Config, "metis_idempotency")
			if err != nil {
				return nil, err
			}
			s.EnableIdempotency(true)
			s.SetIdempotencyStore(sinkIdemAdapter{s: store})
			s.SetIdempotencyKeyTemplate(cfg.Config["idempotency_key_template"])
			startIdempotencyTTLSweep(store, cfg.Config["idempotency_ttl"])
		}
		return s, nil
	case "telegram":
		s := telegram.NewTelegramSink(chatBotToken(cfg.Config), cfg.Config["chat_id"], fmttr)
		// A topic of a forum group; empty posts in General. A topic that is
		// not a number is refused at save rather than on the first message.
		if err := s.SetMessageThreadID(cfg.Config["message_thread_id"]); err != nil {
			return nil, err
		}
		return s, nil
	case "discord":
		return discord.NewDiscordSink(
			cfg.Config["webhook_url"],
			cfg.Config["token"],
			cfg.Config["channel_id"],
			fmttr,
		), nil
	case "slack":
		return slack.NewSlackSink(
			cfg.Config["webhook_url"],
			cfg.Config["token"],
			cfg.Config["channel_id"],
			fmttr,
		), nil
	case "twitter":
		return twitter.NewTwitterSink(cfg.Config["token"], fmttr), nil
	case "facebook":
		return facebook.NewFacebookSink(cfg.Config["access_token"], cfg.Config["page_id"], fmttr), nil
	case "instagram":
		return instagram.NewInstagramSink(cfg.Config["access_token"], cfg.Config["ig_user_id"], fmttr), nil
	case "linkedin":
		return linkedin.NewLinkedInSink(cfg.Config["access_token"], cfg.Config["person_urn"], fmttr), nil
	case "tiktok":
		return sinktiktok.NewTikTokSink(cfg.Config["access_token"], fmttr), nil
	case "fcm":
		fcmCfg, err := sinkfcm.FromMap(cfg.Config)
		if err != nil {
			return nil, err
		}
		fcmCfg.Formatter = fmttr
		// Batching costs a duplicate notification whenever a batch fails after
		// some of it was delivered — FCM has no idempotency key — so it is the
		// operator's call, not the default.
		if strings.EqualFold(strings.TrimSpace(cfg.Config["batch"]), "true") {
			return sinkfcm.NewBatching(fcmCfg)
		}
		return sinkfcm.New(fcmCfg)
	case "googlesheets":
		return sinkgooglesheets.NewGoogleSheetsSink(
			cfg.Config["spreadsheet_id"],
			cfg.Config["range"],
			cfg.Config["operation"],
			cfg.Config["credentials_json"],
			cfg.Config["row_index"],
			cfg.Config["column_index"],
		), nil
	default:
		return nil, fmt.Errorf("unsupported sink type: %s", cfg.Type)
	}
}

// MongoURI is where a MongoDB source connects: its uri, or one built from the
// host, port and login it was given instead.
func MongoURI(cfg map[string]string) string {
	if uri := cfg["uri"]; uri != "" {
		return uri
	}
	if cfg["user"] != "" && cfg["password"] != "" {
		return fmt.Sprintf("mongodb://%s:%s@%s:%s", cfg["user"], cfg["password"], cfg["host"], cfg["port"])
	}
	return fmt.Sprintf("mongodb://%s:%s", cfg["host"], cfg["port"])
}

func BuildConnectionString(cfg map[string]string, sourceType string) string {
	if cs, ok := cfg["connection_string"]; ok && cs != "" {
		return cs
	}
	if cs, ok := cfg["uri"]; ok && cs != "" {
		return cs
	}
	if cs, ok := cfg["url"]; ok && cs != "" {
		return cs
	}

	host := cfg["host"]
	port := cfg["port"]
	user := cfg["user"]
	if user == "" {
		user = cfg["username"]
	}
	password := cfg["password"]
	dbname := cfg["dbname"]

	switch sourceType {
	case "postgres", "yugabyte", "mssql", "oracle", "clickhouse":
		u := &url.URL{
			Scheme: "postgres", // Default
			Host:   fmt.Sprintf("%s:%s", host, port),
			Path:   "/" + dbname,
		}

		switch sourceType {
		case "mssql":
			u.Scheme = "sqlserver"
			u.Path = ""
			q := u.Query()
			q.Set("database", dbname)
			u.RawQuery = q.Encode()
		case "oracle":
			u.Scheme = "oracle"
		case "clickhouse":
			u.Scheme = "clickhouse"
		case "yugabyte":
			u.Scheme = "postgres"
		}

		if user != "" || password != "" {
			u.User = url.UserPassword(user, password)
		}

		if sourceType == "postgres" || sourceType == "yugabyte" {
			// CanonicalSSLMode: SSL Mode is free text, often a secret, so a
			// stored connector can say "disabled", which the driver refuses.
			sslmode := pgxutil.CanonicalSSLMode(cfg["sslmode"])
			if sslmode == "" {
				sslmode = "disable"
			}
			q := u.Query()
			q.Set("sslmode", sslmode)

			// Propagate the optional pooler markers so the pgx layer can switch to
			// a PgBouncer-safe query mode (transaction/statement pooling cannot use
			// server-side prepared statements). These keys are stripped before the
			// string reaches pgx (see pkg/infra/pgxutil).
			//
			// Auto-detect the well-known PgBouncer port 6432 and enable pgbouncer
			// mode by default if no explicit preference was provided.
			if port == "6432" && cfg["pgbouncer"] == "" && cfg["pool_mode"] == "" {
				q.Set("pgbouncer", "true")
			}

			if v := strings.TrimSpace(cfg["pgbouncer"]); v != "" {
				q.Set("pgbouncer", v)
			}
			if v := strings.TrimSpace(cfg["pool_mode"]); v != "" {
				q.Set("pool_mode", v)
			}
			// The size of the pool every workflow on this source shares, per
			// worker. Anything but a positive number keeps Hermod's default.
			if n, err := strconv.Atoi(strings.TrimSpace(cfg["pool_max_conns"])); err == nil && n > 0 {
				q.Set("pool_max_conns", strconv.Itoa(n))
			}
			// How long the pool keeps a connection. Anything but a positive
			// duration keeps Hermod's default.
			for _, key := range []string{"pool_max_conn_idle_time", "pool_max_conn_lifetime"} {
				if d, err := time.ParseDuration(strings.TrimSpace(cfg[key])); err == nil && d > 0 {
					q.Set(key, d.String())
				}
			}
			u.RawQuery = q.Encode()
		}

		return u.String()

	case "mysql", "mariadb":
		return mysqlDSN(host, port, user, password, dbname)

	case "sqlite":
		if cfg["path"] != "" {
			return cfg["path"]
		}
		// The SQLite sink form saved its file under db_path until it was
		// fixed to write path; sinks saved then must keep opening that file.
		return cfg["db_path"]
	case "rabbitmq", "rabbitmq_queue":
		useSSL := strings.EqualFold(cfg["use_ssl"], "true")
		u := &url.URL{
			Scheme: "amqp", // Default for queue
			Host:   fmt.Sprintf("%s:%s", host, port),
			Path:   "/" + dbname, // vhost
		}
		if useSSL {
			u.Scheme = "amqps"
		}

		if sourceType == "rabbitmq" {
			u.Scheme = "rabbitmq-stream"
			if useSSL {
				u.Scheme = "rabbitmq-streams"
			}
			if port == "" {
				p := "5552"
				if useSSL {
					p = "5551"
				}
				u.Host = fmt.Sprintf("%s:%s", host, p)
			}
		} else {
			if port == "" {
				p := "5672"
				if useSSL {
					p = "5671"
				}
				u.Host = fmt.Sprintf("%s:%s", host, p)
			}
		}
		if user != "" || password != "" {
			u.User = url.UserPassword(user, password)
		}
		return u.String()
	default:
		return ""
	}
}

// buildWSTLSConfig constructs a tls.Config from common WebSocket TLS keys.
// Supported keys:
// - insecure_skip_verify: "true" to skip verification (not recommended)
// - server_name: SNI override
// - ca_cert_pem: custom root certificate(s) in PEM format
// - pin_sha256: base64-encoded SHA256 of the peer leaf certificate (returned separately)
func buildWSTLSConfig(m map[string]string) (*tls.Config, string) {
	insecure := strings.EqualFold(strings.TrimSpace(m["insecure_skip_verify"]), "true")
	serverName := strings.TrimSpace(m["server_name"])
	caPEM := strings.TrimSpace(m["ca_cert_pem"])
	pin := strings.TrimSpace(m["pin_sha256"]) // return separately

	if !insecure && serverName == "" && caPEM == "" {
		// No TLS customization; let defaults apply
		if pin == "" {
			return nil, ""
		}
		// Pinning without other options still requires a tls.Config instance
		return &tls.Config{}, pin
	}

	cfg := &tls.Config{}
	if insecure {
		cfg.InsecureSkipVerify = true
	}
	if serverName != "" {
		cfg.ServerName = serverName
	}
	if caPEM != "" {
		pool := x509.NewCertPool()
		if ok := pool.AppendCertsFromPEM([]byte(caPEM)); ok {
			cfg.RootCAs = pool
		}
	}
	return cfg, pin
}

// substituteConnectorEnv expands ${NAME} in every setting from the HERMOD_ENV_
// variables (config.SubstituteConnectorEnvVars), into a copy: the map belongs
// to the caller, and writing into it put resolved values into a stored config.
func substituteConnectorEnv(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = config.SubstituteConnectorEnvVars(v)
	}
	return out
}

// splitList reads a comma-separated setting the way the forms show one,
// "node1:9042, node2:9042": each entry trimmed, empty entries dropped. A
// plain strings.Split kept the space after each comma, so every host but the
// first failed to resolve.
func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
