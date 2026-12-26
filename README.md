# Fault-Tolerant Multi-Agent Alert Triage on Dapr

A distributed multi-agent security alert triage system built in Go on **Dapr**, comparing **Orchestration** (Dapr Workflows), **Choreography** (Dapr Pub/Sub over Redis Streams), and a **Single-Agent** baseline across latency, token cost, throughput scaling, idempotency, and crash recovery.

---

## Prerequisites

- **Docker** & **Docker Compose v2** (`docker compose`)
- **Go** (1.22+)
- **Python 3** (for experiment orchestration, analysis, and plotting)
- **curl**

---

## 1. Data & Dependency Setup

Run the setup script from the repository root to download the CTU-13 network capture and Feodo Tracker IP blocklist, fetch Go modules, and generate the incident bundles in `data/bundles/incidents`:

```bash
chmod +x scripts/setup.sh
./scripts/setup.sh
```

---

## 2. Deploying the System

Each architectural pattern is isolated as a Docker Compose profile on the `triage-agents` network. Shared infrastructure (`redis`, `placement`, `scheduler`, `llm-mock`) starts automatically with any profile.

### Orchestration (Dapr Workflows)
```bash
docker compose --profile orchestration up --build
```

### Choreography (Dapr Pub/Sub / Redis Streams)
```bash
docker compose --profile choreography up --build
```

### Single-Agent Baseline
```bash
docker compose --profile single-agent up --build
```

### Useful Endpoints
- **Diagrid Dev Dashboard:** `http://localhost:9191`
- **Mock LLM (`llm-mock`):** `http://localhost:8080/v1` (stats at `/stats`)

### Teardown (Clean State)
Always tear down with `-v` between experiments to flush Redis state, streams, and Dapr Scheduler Etcd data:
```bash
docker compose --profile orchestration --profile choreography --profile single down -v
```

---

## 3. Reproducing the Experiments

### Experiment 1: Architecture Comparison (Latency, Token Cost & Accuracy)
Runs `single-agent`, `orchestration`, and `choreography` sequentially over the 25-incident bundle (3 runs each).
- By default, services use `llm-mock` (`fixtures.json`). To reproduce the live-model benchmark, point `LLM_BASE_URL` to your `llama.cpp` server (e.g., `Foundation-Sec-8B-Instruct-GGUF` over SSH port-forwarding).

```bash
# Run each profile sequentially (repeat 3 times per profile)
SEQUENTIAL=true docker compose --profile single up --build --abort-on-container-exit
SEQUENTIAL=true docker compose --profile orchestration up --build --abort-on-container-exit
SEQUENTIAL=true docker compose --profile choreography up --build --abort-on-container-exit

# Aggregate latency, token usage, cost, and accuracy into results/architecture_results.md
python3 experiments/analyze_architecture.py
```

### Experiment 2: Load and Throughput Scaling
Sweeps concurrent burst sizes (`LOAD_INCIDENT_COUNT`) across `orchestration` and `choreography` using `llm-mock` and records drain throughput and latency percentiles (`p50`, `p95`, `p99`) to `results/load_summary.csv`:

```bash
python3 experiments/load/run_load_experiment.py
```

> **Note:** To adjust Choreography's subscriber concurrency cap before running high-burst sweeps, edit `concurrency`, `queueDepth`, and `processingTimeout` in `dapr_components/incidentsPubSub.yaml`.

### Experiment 3: Idempotency & Duplicate LLM Cost Prevention
Submits each incident twice back-to-back (`DUPLICATE_PUBLISH_COUNT=2`) with `lockstore` + `llmcache` enabled (`with`) and disabled (`without`), then aggregates `llm_stats.json` into `results/idempotency_summary.csv`:

```bash
chmod +x experiments/idempotency/run_all.sh experiments/idempotency/run_idempotency.sh
./experiments/idempotency/run_all.sh
python3 experiments/idempotency/analyze_idempotency.py
```

### Experiment 4: Fault Tolerance & Crash Recovery
Injects mid-run container kills—**Scenario A** (`evidence-agent` kill) and **Scenario B** (`orchestration` / sidecar kill)—and measures completion rate, recovery time, and duplicate output events in `results/failures_summary.csv`:

```bash
chmod +x experiments/failures/run_all.sh experiments/failures/run_scenario.sh
./experiments/failures/run_all.sh
python3 experiments/failures/analyze_run.py
```

---

## 4. Generating Plots & Architecture Diagrams

### Experiment Plots
Generate the throughput and `p99` latency plots (`inc/load_throughput.pdf`, `inc/load_p99_latency.pdf`) from `results/load_summary.csv`:

```bash
python3 experiments/load/run_load_experiment.py --plot-only
```
*(If your plotting script is separate, run it against `results/load_summary.csv` and place the output PDFs in `inc/` for the LaTeX report.)*

### Architecture Diagrams (Optional)
If using Graphviz `.dot` sources:
```bash
dot -Tpdf orchestration_architecture.dot -o inc/orchestration_architecture.pdf
dot -Tpdf choreography_architecture.dot -o inc/choreography_architecture.pdf
```

---

## Repository Layout

```text
.
├── cmd/
│   ├── agents/                 # Shared gRPC agent server & handlers
│   ├── evidence-agent/         # Specialist: LLM evidence analysis (:50051)
│   ├── threatintel-agent/      # Specialist: CSV IP blocklist lookup (:50052)
│   ├── critic-agent/           # Synthesizer: final triage decision (:50053)
│   ├── single-agent/           # Single-agent baseline
│   ├── llm_mock/               # Deterministic fixture-backed mock LLM (:8080)
│   └── patterns/
│       ├── orchestration/      # Dapr Workflow runner & activities
│       └── choreography/       # Redis Streams event publisher
├── dapr_components/            # Dapr YAML manifests (pubsub, state, lock, resiliency)
├── experiments/                # Benchmark harnesses & analysis scripts
├── internal/                   # Models, gRPC protos, LLM client, Dapr store wrappers
├── results/                    # Raw logs and aggregated CSV/Markdown summaries
├── docker-compose.yml          # Multi-profile deployment stack
└── setup.sh                    # Data download & incident bundle builder
```