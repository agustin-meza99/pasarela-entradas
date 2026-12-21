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

## 4. Registro de Hallazgos (Confirmados vs. Falsos Positivos)

Completa esta tabla tras correr ZAP contra Vultr y guarda el reporte HTML/capturas en esta misma carpeta:

| ID ZAP | Alerta | Severidad ZAP | Endpoint / Recurso | Clasificación | Justificación / Acción |
|---|---|---|---|---|---|
| `ZAP-01` | *(Ej. Absence of Anti-CSRF Tokens)* | Baja / Info | `/api/*` | Falso positivo / Aceptado | API JSON protegida por cabeceras personalizadas (`X-Pase`, `X-Clave-Admin`), no cookies de sesión. |
| `ZAP-02` | *(Completar tras escaneo en Vultr)* | — | — | — | — |
