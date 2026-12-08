// Package sim is a small toolkit for synthesising OpenTelemetry signals:
// services with replicas, traces built in virtual time, and a metric registry.
package sim

import (
	"fmt"
	"math/rand/v2"

	"oteloscope/internal/otelsim/otlp"
)

// Service is a logical service with one or more replicas.
type Service struct {
	Name      string
	Version   string
	Language  string // go, java, python, nodejs, rust, infra
	Scope     string // instrumentation scope for spans and logs
	Instances []*Instance
}

// Instance is one replica; it owns the OTLP resource its telemetry is sent with.
type Instance struct {
	Service *Service
	ID      string
	Res     *otlp.Resource
}

// NewService creates a service with n replicas on the given cluster.
func NewService(name, version, lang, scope string, replicas int, extra ...otlp.KeyValue) *Service {
	s := &Service{Name: name, Version: version, Language: lang, Scope: scope}
	sdk := map[string]string{"go": "go", "java": "java", "python": "python", "nodejs": "nodejs", "rust": "rust"}[lang]
	for i := 0; i < replicas; i++ {
		pod := fmt.Sprintf("%s-%s-%s", name, podHash(name, 0), podHash(name, i+1))
		in := &Instance{Service: s, ID: pod}
		attrs := otlp.Attrs{
			otlp.Str("service.name", name),
			otlp.Str("service.namespace", "shop"),
			otlp.Str("service.version", version),
			otlp.Str("service.instance.id", pod),
			otlp.Str("deployment.environment.name", "production"),
			otlp.Str("k8s.cluster.name", "eu-central-1"),
			otlp.Str("k8s.namespace.name", "shop"),
			otlp.Str("k8s.pod.name", pod),
			otlp.Str("host.name", fmt.Sprintf("node-%02d", 1+(len(name)*7+i*3)%6)),
			otlp.Str("cloud.provider", "aws"),
			otlp.Str("cloud.region", "eu-central-1"),
		}
		if sdk != "" {
			attrs = append(attrs, otlp.Str("telemetry.sdk.name", "opentelemetry"), otlp.Str("telemetry.sdk.language", sdk), otlp.Str("telemetry.sdk.version", "1.31.0"))
		}
		attrs = append(attrs, extra...)
		in.Res = &otlp.Resource{Attributes: attrs}
		s.Instances = append(s.Instances, in)
	}
	return s
}

// Pick returns a random replica.
func (s *Service) Pick(r *rand.Rand) *Instance { return s.Instances[r.IntN(len(s.Instances))] }

// podHash derives a stable pseudo pod suffix.
func podHash(name string, i int) string {
	h := uint32(2166136261)
	for _, c := range name {
		h = (h ^ uint32(c)) * 16777619
	}
	h = (h ^ uint32(i)) * 16777619
	const al = "bcdfghjklmnpqrstvwxz2456789"
	n := 5
	if i == 0 {
		n = 9
	}
	b := make([]byte, n)
	for k := range b {
		b[k] = al[h%uint32(len(al))]
		h = h/uint32(len(al)) + uint32(k)*2654435761
	}
	return string(b)
}
