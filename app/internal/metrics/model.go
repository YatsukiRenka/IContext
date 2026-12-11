package metrics

import "time"

type Dashboard struct {
	Range       string            `json:"range"`
	StepSeconds int               `json:"step_seconds"`
	UpdatedAt   time.Time         `json:"updated_at"`
	Sources     Sources           `json:"sources"`
	KPI         KPI               `json:"kpi"`
	Series      Series            `json:"series"`
	Codebases   []Codebase        `json:"codebases"`
	Errors      map[string]string `json:"errors"`
}

type Sources struct {
	Prometheus bool `json:"prometheus"`
	TEI        bool `json:"tei"`
	Milvus     bool `json:"milvus"`
}

type KPI struct {
	Codebases         float64 `json:"codebases"`
	Chunks            float64 `json:"chunks"`
	ClientsOnline     int     `json:"clients_online"`
	ClientsPaired     int     `json:"clients_paired"`
	TokensTotal       float64 `json:"tokens_total"`
	RequestsTotal     float64 `json:"requests_total"`
	TextsTotal        float64 `json:"texts_total"`
	SearchesTotal     float64 `json:"searches_total"`
	TokensRange       float64 `json:"tokens_range"`
	RequestsRange     float64 `json:"requests_range"`
	SearchesRange     float64 `json:"searches_range"`
	ChunksRange       float64 `json:"chunks_range"`
	TokenRate         float64 `json:"token_rate"`
	Queue             float64 `json:"queue"`
	LatencyP95Seconds float64 `json:"latency_p95_seconds"`
	WritingCodebases  float64 `json:"writing_codebases"`
}

type Point [2]float64

type Series struct {
	TokenRate    []Point `json:"token_rate"`
	EmbedPerMin  []Point `json:"embed_per_min"`
	SearchPerMin []Point `json:"search_per_min"`
	InsertRate   []Point `json:"insert_rate"`
}

type Codebase struct {
	Path       string  `json:"path"`
	Collection string  `json:"collection"`
	Chunks     float64 `json:"chunks"`
	WriteRate  float64 `json:"write_rate"`
}
