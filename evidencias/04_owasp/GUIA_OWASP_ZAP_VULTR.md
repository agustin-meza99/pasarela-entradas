# Guía de Pruebas Dinámicas de Seguridad — OWASP ZAP contra VPS Vultr

> **Objetivo:** Validar dinámicamente (DAST) la postura de **Seguridad (ISO/IEC 25010)** frente al **OWASP Top 10** en el entorno desplegado en Vultr (`https://ticketperu.duckdns.org` o `https://<IP_VULTR>:8443`).

---

## 1. Preparación previa en el VPS Vultr

1. Verifica que el despliegue esté actualizado con la rama `main` de `agustin-meza99/pasarela-entradas` (con las correcciones de Fase 3).
2. Confirma que `.env` tiene valores seguros (`POSTGRES_PASSWORD`, `ADMIN_CLAVE`, `SECRETO`, `ANTIBOTS=1`).
3. Durante el escaneo pasivo/baseline de ZAP, si deseas evitar bloqueos `429` del antibots, usa un entorno de pruebas controlado o anota la tasa de `429` como evidencia positiva de **RNF-05**.

---

## 2. Ejecución de OWASP ZAP (Baseline Scan con Docker)

Desde tu máquina local o desde la VM Ubuntu/atacante (sin instalar ZAP manualmente):

```bash
mkdir -p evidencias/04_owasp/reportes

docker run --rm -v "$(pwd)/evidencias/04_owasp/reportes:/zap/wrk:rw" \
  ghcr.io/zaproxy/zaproxy:stable \
  zap-baseline.py \
  -t https://ticketperu.duckdns.org \
  -r zap_baseline_report.html \
  -J zap_baseline_report.json \
  -w zap_baseline_report.md
```

### Verificación complementaria de TLS 1.3 estricto (RNF-04)

```bash
# Debe fallar (TLS 1.2 rechazado)
curl --tlsv1.2 --tls-max 1.2 -Iv https://ticketperu.duckdns.org/api/salud

# Debe responder 200 OK (TLS 1.3 aceptado)
curl --tlsv1.3 -Iv https://ticketperu.duckdns.org/api/salud
```

---

## 3. Checklist OWASP Top 10 (DAST)

- [ ] **A01 — Broken Access Control:** `POST /api/reservas` sin `X-Pase` → `403`; `GET /api/admin/resumen` y `POST /api/metricas/reiniciar` sin `X-Clave-Admin` → `401`; `GET /api/entradas/{codigo}` con correo ajeno → `404`.
- [ ] **A02 — Cryptographic Failures:** Solo TLS 1.3 aceptado; HSTS presente en HTTPS; pases y QR firmados con HMAC-SHA256; sin PAN en respuestas ni BD.
- [ ] **A03 — Injection (SQLi / XSS):** Parámetros `$1, $2` en PostgreSQL (`pgx`); sin `dangerouslySetInnerHTML` en el renderizado del QR en React.
- [ ] **A04 — Insecure Design:** Reserva atómica (`sala`) + índice único `uq_orden_por_asiento` + `FOR UPDATE` en validación de puerta.
- [ ] **A05 — Security Misconfiguration:** `server_tokens off` en Nginx; `X-Content-Type-Options: nosniff`, `X-Frame-Options: SAMEORIGIN`, `Referrer-Policy`, `Permissions-Policy`, `Cache-Control: no-store` en `/api/*`; errores `500` genéricos sin trazas SQL.
- [ ] **A06 — Vulnerable Components:** Imágenes Docker sin root, `pip --only-binary :all:` con versión fijada, acciones de GitHub fijadas por commit SHA.
- [ ] **A07 — Identification & Authentication Failures:** Comparación en tiempo constante `hmac.Equal` para `X-Clave-Admin` y expiración de pases.

---

## 4. Resultados Reales Ejecutados (22/12/2026 contra `https://ticketperu-2026.duckdns.org`)

- **Resumen OWASP ZAP Baseline (`ghcr.io/zaproxy/zaproxy:stable`):** **`PASS: 60` · `FAIL: 0` · `WARN: 8`** (0 vulnerabilidades Críticas o Altas).
- **Reportes adjuntos:** [zap_baseline_report.html](zap_baseline_report.html) · [zap_baseline_report.md](zap_baseline_report.md) · [zap_baseline_report.json](zap_baseline_report.json).

| ID ZAP | Alerta | Riesgo ZAP | Recurso | Clasificación | Justificación / Acción |
|---|---|---|---|---|---|
| `10055` | CSP: Failure to Define Directive with No Fallback | Medio | `/` | **Confirmado (Mejora)** | Añadir `frame-ancestors 'self'` y `form-action 'self'` en la cabecera `Content-Security-Policy` de Nginx. |
| `90003` | Sub Resource Integrity (SRI) Attribute Missing | Medio | `/` (`checkout.culqi.com/js/v4`) | **Riesgo aceptado (Tercero)** | Script oficial de Culqi v4 actualizado dinámicamente por la pasarela; fijar hash SRI rompería pagos ante rotaciones de Culqi. |
| `10020` | Multiple `X-Frame-Options` Header Entries | Medio/Bajo | `/` | **Confirmado (Mejora)** | Tanto el backend Go (`router.go`) como Nginx enviaban `X-Frame-Options: SAMEORIGIN`; dejarlo en una sola capa (o usar `proxy_hide_header` en Nginx). |
| `10017` | Cross-Domain JavaScript Source File Inclusion | Bajo | `/` (`checkout.culqi.com/js/v4`) | **Falso positivo / Necesario** | Inclusión legítima requerida para tokenización PCI-DSS en el cliente con Culqi Checkout v4. |
| `90004` | Cross-Origin-Embedder-Policy (COEP) Missing | Bajo | `/`, `/assets/*` | **Riesgo aceptado** | Omitido deliberadamente para permitir el reproductor embebido de Spotify y el modal de Culqi Checkout. |
| `10015` | Re-examine Cache-control Directives | Informativo | `/` | **Informativo** | Aplica solo al HTML estático; las rutas `/api/*` ya devuelven `Cache-Control: no-store`. |
| `10049` | Storable and Cacheable Content | Informativo | `/assets/*`, `/favicon.svg` | **Informativo** | Activos estáticos públicos sin datos personales (cacheables por diseño). |
| `10109` | Modern Web Application | Informativo | `/` | **Informativo** | Detección informativa de SPA en React/Vite. |
