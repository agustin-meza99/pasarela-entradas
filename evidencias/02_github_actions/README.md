# Evidencias 02 — GitHub Actions (CI, Tests y Cobertura)

Guarda aquí las capturas de pantalla de la pestaña **Actions** en `https://github.com/agustin-meza99/pasarela-entradas/actions`:

1. `01_workflow_verde.png` — Vista general de las ejecuciones exitosas del workflow `CI - Calidad y Cobertura (SonarQube Cloud)`.
2. `02_pasos_job_ci.png` — Detalle de pasos en verde: Checkout, Setup Go (`go.mod`), `go vet ./...`, `go test -v -race ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out` y `SonarSource/sonarqube-scan-action`.
3. `03_log_cobertura.png` — Salida de consola con el resumen de pruebas unitarias (`PASS`) y cobertura por paquete/función.
