# Índice de Evidencias — Proyecto de Calidad de Software (ISO/IEC 25010)

Repositorio auditado: **`agustin-meza99/pasarela-entradas`** (rama `main`)  
Factores ISO/IEC 25010 priorizados: **Seguridad**, **Fiabilidad** y **Mantenibilidad**.

---

## Mapa de evidencias por sección del informe

| Sección del informe | Carpeta / Archivo de evidencia | Qué demostrar en el documento |
|---|---|---|
| **I. Introducción y Alcance** | [sonar-project.properties](../sonar-project.properties) · [ci.yml](../.github/workflows/ci.yml) | Alcance real evaluado (~4.8k LOC: backend Go 1.25, frontend React/TS, Docker/Nginx y scripts de pruebas), exclusiones justificadas y norma ISO/IEC 25010. |
| **II. Contexto y Justificación** | [01_sonarqube/](01_sonarqube/README.md) (`01_linea_base_antes.png`) | Problemática detectada en la línea base (`f77c4744`): **Seguridad E (29–30 problemas abiertos)**, cobertura sin medir y ausencia de pipeline CI. |
| **III. Planificación del Proyecto** | [ci.yml](../.github/workflows/ci.yml) · [02_github_actions/](02_github_actions/README.md) | Recursos tecnológicos (GitHub Actions, Go `vet`/`test -race`, SonarQube Cloud, Postman, OWASP ZAP) y métricas de éxito (Seguridad E→A, Fiabilidad A, Mantenibilidad A, cobertura medida). |
| **IV. Modelo de Calidad (ISO/IEC 25010)** | [01_sonarqube/](01_sonarqube/README.md) · [04_owasp/](04_owasp/GUIA_OWASP_ZAP_VULTR.md) | Evidencia objetiva en las 3 características priorizadas: **Seguridad** (OWASP Top 10, HMAC, TLS 1.3, sin XSS ni secretos hardcodeados), **Fiabilidad** (`rows.Err()`, `UPDATE` atómico, `uq_orden_por_asiento`, pruebas `-race`) y **Mantenibilidad** (`golangci-lint`, `oxlint`, SonarQube rating A, duplicación 1.1%). |
| **V. Estrategia de Aseguramiento** | [02_github_actions/](02_github_actions/README.md) · [03_postman/](03_postman/pasarela-entradas.postman_collection.json) · [04_owasp/](04_owasp/GUIA_OWASP_ZAP_VULTR.md) | Combinación de análisis estático (SonarQube Cloud + `go vet` + `oxlint`) y pruebas dinámicas (pruebas unitarias Go + colección Postman + OWASP ZAP sobre Vultr). |
| **VI. Ejecución (Antes vs. Después)** | [01_sonarqube/](01_sonarqube/README.md) · [02_github_actions/](02_github_actions/README.md) · [03_postman/](03_postman/pasarela-entradas.postman_collection.json) · [04_owasp/](04_owasp/GUIA_OWASP_ZAP_VULTR.md) | Trazabilidad por commits lógicos en GitHub (`861e221` CI + cobertura → `806fa2f` seguridad Go/CI → `1e61860` DOM XSS React → `d558df1` Docker/Compose/Scripts), resultados de Postman y reporte OWASP ZAP. |

---

## Cómo usar la colección de Postman contra tu VPS de Vultr

1. En Postman, importa [pasarela-entradas.postman_collection.json](03_postman/pasarela-entradas.postman_collection.json) y el entorno [vultr.postman_environment.json](03_postman/vultr.postman_environment.json).
2. Selecciona el entorno **Pasarela Entradas - VPS Vultr** y ajusta `base_url` (ej. `https://ticketperu.duckdns.org` o `http://<IP_VULTR>:8000`) y `admin_clave`.
3. Ejecuta la colección con **Collection Runner** y guarda la captura de los tests en verde en `evidencias/03_postman/`.
