# Evidencias 01 — SonarQube Cloud (Antes vs. Después)

Guarda aquí las capturas de pantalla de SonarQube Cloud (`https://sonarcloud.io/project/overview?id=agustin-meza99_pasarela-entradas`):

1. `01_linea_base_antes.png` — Estado inicial (`f77c4744` / `861e221`): **Seguridad E (29–30 problemas)**, cobertura recién activada por CI.
2. `02_issues_seguridad_antes.png` — Listado de vulnerabilidades Blocker/Critical/Major detectadas (DOM XSS en `CheckoutCulqiModal.tsx`, secreto en `nginx/Dockerfile`, `COPY . .` en `Dockerfile.atacante`, credenciales en `docker-compose.yml`, TLS deshabilitado en `pruebas/*.py`, SHA sin fijar en `ci.yml`).
3. `03_post_correccion_despues.png` — Estado tras aplicar la Fase 3 (commits `806fa2f`, `1e61860`, `d558df1`): mejora en **Seguridad**, **Fiabilidad**, **Mantenibilidad** y **Cobertura**.
4. `04_cobertura_go.png` — Detalle de cobertura en `internal/config`, `internal/service`, `internal/handler` e `internal/repository`.
