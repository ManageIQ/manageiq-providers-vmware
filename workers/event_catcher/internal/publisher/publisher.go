// Package publisher publishes events to the manageiq.ems Kafka topic; see README.md.
//
// As in manageiq-messaging, SASL is only used with TLS; without SSL credentials are not sent.
package publisher

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"github.com/ManageIQ/manageiq-providers-vmware/workers/event_catcher/internal/parser"
)

const topic = "manageiq.ems"

var deliveryTimeout = 60 * time.Second

type Publisher interface {
	Publish(ctx context.Context, e *parser.Event) error
	Close()
}

type Config struct {
	Host          string
	Hosts         []string
	Port          int
	Username      string
	Password      string
	SSL           bool
	CAFile        string
	SASLMechanism string
	EmsID         []byte
}

type KafkaPublisher struct {
	client *kgo.Client
	emsID  []byte
	log    *slog.Logger
}

func seedBrokers(cfg Config) []string {
	hosts := cfg.Hosts
	if len(hosts) == 0 {
		hosts = []string{cfg.Host}
	}
	seeds := make([]string, len(hosts))
	for i, h := range hosts {
		seeds[i] = fmt.Sprintf("%s:%d", h, cfg.Port)
	}
	return seeds
}

func New(cfg Config, log *slog.Logger) (*KafkaPublisher, error) {
	emsID := emsIDString(cfg.EmsID)

	opts := []kgo.Opt{
		kgo.SeedBrokers(seedBrokers(cfg)...),
		kgo.ClientID(fmt.Sprintf("vmware-event-catcher-%s", emsID)),
		// The broker may not grant the ACL that franz-go's default idempotent writes need.
		kgo.DisableIdempotentWrite(),
		kgo.RecordDeliveryTimeout(deliveryTimeout),
	}

	if cfg.SSL {
		tlsCfg, err := buildTLS(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("publisher TLS config: %w", err)
		}
		opts = append(opts, kgo.DialTLSConfig(tlsCfg))

		saslMech, err := buildSASL(cfg.SASLMechanism, cfg.Username, cfg.Password)
		if err != nil {
			return nil, err
		}
		opts = append(opts, kgo.SASL(saslMech))
	}

	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("kafka NewClient: %w", err)
	}

	return &KafkaPublisher{client: client, emsID: []byte(emsID), log: log}, nil
}

func (p *KafkaPublisher) Publish(ctx context.Context, e *parser.Event) error {
	body, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}

	rec := &kgo.Record{
		Topic: topic,
		Value: body,
		Headers: []kgo.RecordHeader{
			{Key: "sender", Value: p.emsID},
			{Key: "event_type", Value: []byte(e.EventType)},
			{Key: "encoding", Value: encodingJSON},
		},
	}

	results := p.client.ProduceSync(ctx, rec)
	if err := results.FirstErr(); err != nil {
		return fmt.Errorf("kafka produce: %w", err)
	}

	p.log.Debug("published event", "event_type", e.EventType, "topic", topic)
	return nil
}

func (p *KafkaPublisher) Close() {
	p.client.Close()
}

var encodingJSON = []byte("json")

func buildTLS(caFile string) (*tls.Config, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile == "" {
		return tlsCfg, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("read ca_file %q: %w", caFile, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("ca_file %q: no valid PEM certificates found", caFile)
	}
	tlsCfg.RootCAs = pool
	return tlsCfg, nil
}

func buildSASL(mechanism, username, password string) (sasl.Mechanism, error) {
	if mechanism == "" {
		mechanism = "PLAIN"
	}
	switch strings.ToUpper(mechanism) {
	case "PLAIN":
		return plain.Auth{
			User: username,
			Pass: password,
		}.AsMechanism(), nil
	case "SCRAM-SHA-256":
		return scram.Auth{
			User: username,
			Pass: password,
		}.AsSha256Mechanism(), nil
	case "SCRAM-SHA-512":
		return scram.Auth{
			User: username,
			Pass: password,
		}.AsSha512Mechanism(), nil
	default:
		return nil, fmt.Errorf("unsupported sasl_mechanism %q: supported values are PLAIN, SCRAM-SHA-256, SCRAM-SHA-512", mechanism)
	}
}

func emsIDString(raw []byte) string {
	s := string(raw)
	if unquoted, err := strconv.Unquote(s); err == nil {
		return unquoted
	}
	return s
}
