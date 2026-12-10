package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/schema/productagentruntime"
	coreconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	sigjson "sigs.k8s.io/json"
)

func retainedAnchor(ctx context.Context, path string) (productagentruntime.RetainedContentAnchor, error) {
	var anchor productagentruntime.RetainedContentAnchor
	checked, err := os.Lstat(path)
	if err != nil || coreconfig.VerifyPrivateFiles(ctx, []string{path}) != nil {
		return anchor, errors.New("retained maintenance anchor is not a protected regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return anchor, errors.New("retained maintenance anchor unavailable")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(checked, opened) || checked.Mode() != opened.Mode() {
		return anchor, errors.New("retained maintenance anchor changed before it was read")
	}
	raw, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(raw) > 4096 {
		return anchor, errors.New("invalid retained maintenance anchor")
	}
	return decodeRetainedAnchor(raw)
}

func decodeRetainedAnchor(raw []byte) (productagentruntime.RetainedContentAnchor, error) {
	var anchor productagentruntime.RetainedContentAnchor
	violations, err := sigjson.UnmarshalStrict(raw, &anchor, sigjson.DisallowDuplicateFields, sigjson.DisallowUnknownFields)
	if err != nil || len(violations) != 0 {
		return anchor, errors.New("invalid retained maintenance anchor")
	}
	return anchor, nil
}

func retainedSocketConfig(dsn string, anchor productagentruntime.RetainedContentAnchor) (*pgx.ConnConfig, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil || !strings.HasPrefix(cfg.Host, "/") || cfg.Host != anchor.SocketDirectory || cfg.Port != anchor.Port || len(cfg.Fallbacks) != 0 || cfg.User != "postgres" {
		return nil, errors.New("retained preparation requires the single approved maintenance socket")
	}
	return cfg, nil
}

func reviewNetworkDenied(cfg *pgx.ConnConfig) func(context.Context) error {
	probe := cfg.Copy()
	probe.User, probe.Password = "product_review_runtime", ""
	loopback := probe.Copy()
	loopback.Host = "127.0.0.1"
	defaultDB := loopback.Copy()
	defaultDB.Database = "postgres"
	return func(ctx context.Context) error {
		for _, cfg := range []*pgx.ConnConfig{probe, loopback, defaultDB} {
			conn, err := pgx.ConnectConfig(ctx, cfg)
			if conn != nil {
				_ = conn.Close(ctx)
			}
			var serverError *pgconn.PgError
			if !errors.As(err, &serverError) || serverError.Code != "28000" || !strings.HasPrefix(serverError.Message, "pg_hba.conf rejects connection") {
				return errors.New("Review role is not rejected by the active socket and loopback rules")
			}
		}
		return nil
	}
}
