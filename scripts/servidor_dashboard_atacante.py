#!/usr/bin/env python3
"""Servidor Web Dashboard en Tiempo Real para el Atacante (Puerto 5665).

Permite:
- Configurar dinámicamente la URL / IP objetivo (ej. https://ticketperu.duckdns.org).
- Formulario de parámetros en vivo: cantidad de personas simuladas (50k, 100k, 250k, 500k), duración y concurrencia.
- Ejecución directa de pruebas RNF con telemetría en tiempo real y salida de terminal.
"""
import http.server
import json
import os
import ssl
import subprocess
import threading
import time
import urllib.parse

PUERTO = 5665
OBJETIVO_DEFAULT = os.environ.get("BASE", "https://ticketperu.duckdns.org")

ESTADO = {
    "ejecutando": False,
    "prueba_actual": None,
    "objetivo": OBJETIVO_DEFAULT,
    "salida_consola": "Listo para iniciar pruebas...\nObjetivo configurado: " + OBJETIVO_DEFAULT,
    "ultima_actualizacion": time.strftime("%Y-%m-%d %H:%M:%S"),
    "metricas": {
        "p50": 0.0,
        "p90": 0.0,
        "p95": 0.0,
        "p99": 0.0,
        "reqs_total": 0,
        "sobreventa": 0,
        "fallos": 0,
    },
}


def leer_metricas_k6():
    ruta = "/root/pasarela-entradas/resultados/k6.json"
    if not os.path.exists(ruta):
        ruta = "resultados/k6.json"
    if os.path.exists(ruta):
        try:
            with open(ruta, "r", encoding="utf-8") as f:
                d = json.load(f)
                m = d.get("metrics", {})
                if "http_req_duration" in m:
                    ESTADO["metricas"]["p50"] = round(m["http_req_duration"].get("values", {}).get("med", 0), 2)
                    ESTADO["metricas"]["p90"] = round(m["http_req_duration"].get("values", {}).get("p(90)", 0), 2)
                    ESTADO["metricas"]["p95"] = round(m["http_req_duration"].get("values", {}).get("p(95)", 0), 2)
                    ESTADO["metricas"]["p99"] = round(m["http_req_duration"].get("values", {}).get("p(99)", 0), 2)
                if "http_reqs" in m:
                    ESTADO["metricas"]["reqs_total"] = m["http_reqs"].get("values", {}).get("count", 0)
        except Exception:
            pass


def ejecutar_comando_fondo(nombre, comando_argv):
    global ESTADO
    ESTADO["ejecutando"] = True
    ESTADO["prueba_actual"] = nombre
    ESTADO["salida_consola"] = f">>> Iniciando {nombre} contra {ESTADO['objetivo']}...\n"
    ESTADO["ultima_actualizacion"] = time.strftime("%Y-%m-%d %H:%M:%S")

    def run():
        global ESTADO
        try:
            workdir = "/root/pasarela-entradas" if os.path.isdir("/root/pasarela-entradas") else os.getcwd()
            proc = subprocess.Popen(
                comando_argv,
                cwd=workdir,
                shell=False,
                stdout=subprocess.PIPE,
                stderr=subprocess.STDOUT,
                text=True,
                bufsize=1,
            )
            lineas = []
            for linea in iter(proc.stdout.readline, ""):
                lineas.append(linea)
                if len(lineas) > 350:
                    lineas.pop(0)
                ESTADO["salida_consola"] = "".join(lineas)
            proc.stdout.close()
            proc.wait()
            leer_metricas_k6()
        except Exception as e:
            ESTADO["salida_consola"] += f"\nError de ejecución: {e}"
        finally:
            ESTADO["ejecutando"] = False
            ESTADO["ultima_actualizacion"] = time.strftime("%Y-%m-%d %H:%M:%S")

    t = threading.Thread(target=run, daemon=True)
    t.start()


HTML_PAGINA = """<!DOCTYPE html>
<html lang="es">
<head>
  <meta charset="UTF-8">
  <title>Dashboard Atacante · Pasarela Teleticket</title>
  <style>
    * { box-sizing: border-box; }
    body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif; background: #0b0f19; color: #f1f5f9; margin: 0; padding: 1.5rem; }
    .container { max-width: 1100px; margin: 0 auto; }
    .header { display: flex; justify-content: space-between; align-items: center; border-bottom: 1px solid #1e293b; padding-bottom: 1rem; margin-bottom: 1.5rem; }
    .title { font-size: 1.4rem; font-weight: 800; }
    .status-badge { padding: 0.35rem 0.85rem; border-radius: 9999px; font-size: 0.8rem; font-weight: bold; }
    .status-idle { background: #065f46; color: #6ee7b7; }
    .status-running { background: #991b1b; color: #fca5a5; animation: pulse 1.5s infinite; }
    @keyframes pulse { 0%, 100% { opacity: 1; } 50% { opacity: 0.6; } }
    
    .panel-form { background: #111827; border: 1px solid #1f2937; border-radius: 8px; padding: 1.25rem; margin-bottom: 1.5rem; }
    .form-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 1rem; align-items: flex-end; }
    .form-group label { display: block; font-size: 0.75rem; font-weight: bold; color: #9ca3af; text-transform: uppercase; margin-bottom: 0.4rem; }
    .form-control { width: 100%; background: #000; border: 1px solid #334155; color: #38bdf8; padding: 0.6rem 0.8rem; border-radius: 6px; font-family: monospace; font-size: 0.9rem; }
    .btn-apply { background: #2563eb; color: #fff; border: 0; padding: 0.65rem 1rem; border-radius: 6px; font-weight: bold; cursor: pointer; height: 38px; width: 100%; }
    .btn-apply:hover { background: #1d4ed8; }

    .actions { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 1rem; margin-bottom: 1.5rem; }
    .btn { background: #1e293b; color: #fff; border: 1px solid #334155; padding: 0.9rem; border-radius: 8px; font-weight: bold; cursor: pointer; text-align: center; transition: all 0.2s; font-size: 0.85rem; }
    .btn:hover { background: #334155; transform: translateY(-2px); }
    .btn-red { background: #D31411; border-color: #ef4444; }
    .btn-red:hover { background: #b91c1c; }
    .btn-mass { background: linear-gradient(135deg, #b91c1c, #7f1d1d); border-color: #f87171; box-shadow: 0 4px 12px rgba(220, 38, 38, 0.3); }
    .btn-mass:hover { background: linear-gradient(135deg, #dc2626, #991b1b); }

    .cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 1rem; margin-bottom: 1.5rem; }
    .card { background: #111827; border: 1px solid #1f2937; border-radius: 8px; padding: 1.2rem; }
    .card-title { font-size: 0.75rem; color: #9ca3af; text-transform: uppercase; font-weight: bold; }
    .card-val { font-size: 1.8rem; font-weight: 900; margin-top: 0.5rem; color: #38bdf8; }
    
    .terminal-box { background: #000; border: 1px solid #1f2937; border-radius: 8px; padding: 1rem; margin-bottom: 1.5rem; }
    pre { margin: 0; font-family: monospace; font-size: 0.8rem; color: #10b981; max-height: 320px; overflow-y: auto; white-space: pre-wrap; word-break: break-all; }
  </style>
</head>
<body>
  <div class="container">
    <div class="header">
      <div>
        <div class="title">Centro de Control de Pruebas de Carga & RNF</div>
        <div style="color: #94a3b8; font-size: 0.85rem; margin-top: 0.2rem;">Atacante: <code>64.177.58.106</code></div>
      </div>
      <div id="statusBadge" class="status-badge status-idle">EN ESPERA</div>
    </div>

    <!-- Formulario de Configuración Dinámica de Ataque -->
    <div class="panel-form">
      <div class="form-grid">
        <div class="form-group" style="grid-column: span 2;">
          <label for="inputTarget">Servidor Objetivo:</label>
          <input type="text" id="inputTarget" class="form-control" value="https://ticketperu.duckdns.org" />
        </div>
        <div class="form-group">
          <label for="selectVolumen">Volumen de Personas:</label>
          <select id="selectVolumen" class="form-control">
            <option value="50000">50,000 personas</option>
            <option value="100000">100,000 personas</option>
            <option value="250000" selected>250,000 personas (Avalancha)</option>
            <option value="300000">300,000 personas (Stress Crítico)</option>
            <option value="500000">500,000 personas (Overload)</option>
          </select>
        </div>
        <div class="form-group">
          <label for="inputVUs">VUs Simultáneos k6:</label>
          <input type="number" id="inputVUs" class="form-control" value="200" min="10" max="2000" />
        </div>
        <div class="form-group">
          <button class="btn-apply" onclick="guardarConfig()">Fijar Parámetros</button>
        </div>
      </div>
    </div>

    <!-- Botonera de Pruebas -->
    <div class="actions">
      <button class="btn btn-red" onclick="disparar('sobreventa')">1. Disparar Sobreventa (RNF-03)</button>
      <button class="btn" onclick="disparar('bots')">2. Test Antibots (RNF-05)</button>
      <button class="btn" onclick="disparar('carga')">3. Carga k6 Personalizada</button>
      <button class="btn" onclick="disparar('latencia')">4. Test Latencia (Percentiles)</button>
      <button class="btn btn-mass" onclick="disparar('masiva_custom')">5. Avalancha Masiva Seleccionada</button>
    </div>

    <!-- Métricas -->
    <div class="cards">
      <div class="card">
        <div class="card-title">Peticiones Totales</div>
        <div class="card-val" id="valReqs">0</div>
      </div>
      <div class="card">
        <div class="card-title">Latencia p95 (Meta &lt; 300ms)</div>
        <div class="card-val" id="valP95" style="color: #10b981;">0.0 ms</div>
      </div>
      <div class="card">
        <div class="card-title">Sobreventa Detectada</div>
        <div class="card-val" style="color: #10b981;">0.00 %</div>
      </div>
      <div class="card">
        <div class="card-title">Latencia Máxima p99</div>
        <div class="card-val" id="valP99" style="color: #fbbf24;">0.0 ms</div>
      </div>
    </div>

    <!-- Salida Terminal -->
    <div class="terminal-box">
      <div style="font-size: 0.75rem; color: #9ca3af; margin-bottom: 0.5rem; font-weight: bold; text-transform: uppercase;">Salida de Terminal en Vivo:</div>
      <pre id="consola">Esperando ejecución...</pre>
    </div>
  </div>

  <script>
    let objetivoCargado = false;

    async function actualizar() {
      try {
        const res = await fetch('/api/estado');
        const data = await res.json();
        
        const badge = document.getElementById('statusBadge');
        if (data.ejecutando) {
          badge.textContent = 'EJECUTANDO: ' + data.prueba_actual;
          badge.className = 'status-badge status-running';
        } else {
          badge.textContent = 'EN ESPERA';
          badge.className = 'status-badge status-idle';
        }

        if (!objetivoCargado && data.objetivo) {
          document.getElementById('inputTarget').value = data.objetivo;
          objetivoCargado = true;
        }

        document.getElementById('consola').textContent = data.salida_consola;
        document.getElementById('valReqs').textContent = data.metricas.reqs_total;
        document.getElementById('valP95').textContent = data.metricas.p95 + ' ms';
        document.getElementById('valP99').textContent = data.metricas.p99 + ' ms';
      } catch (e) {}
    }

    async function guardarConfig() {
      const obj = document.getElementById('inputTarget').value.trim();
      await fetch('/api/objetivo?url=' + encodeURIComponent(obj), { method: 'POST' });
      actualizar();
    }

    async function disparar(tipo) {
      await guardarConfig();
      const volumen = document.getElementById('selectVolumen').value;
      const vus = document.getElementById('inputVUs').value;
      await fetch(`/api/ejecutar?tipo=${tipo}&volumen=${volumen}&vus=${vus}`, { method: 'POST' });
      actualizar();
    }

    setInterval(actualizar, 1500);
    actualizar();
  </script>
</body>
</html>
"""


class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/" or self.path == "/index.html":
            self.send_response(200)
            self.send_header("Content-Type", "text/html; charset=utf-8")
            self.end_headers()
            self.wfile.write(HTML_PAGINA.encode("utf-8"))
        elif self.path == "/api/estado":
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps(ESTADO).encode("utf-8"))
        else:
            self.send_response(404)
            self.end_headers()

    def do_POST(self):
        global ESTADO
        parsed = urllib.parse.urlparse(self.path)
        params = urllib.parse.parse_qs(parsed.query)

        if parsed.path == "/api/objetivo":
            if "url" in params:
                url_limpia = params["url"][0].strip().rstrip("/")
                if not url_limpia.startswith("https://") and not url_limpia.startswith("http://"):
                    url_limpia = "https://" + url_limpia
                parsed_obj = urllib.parse.urlparse(url_limpia)
                if parsed_obj.scheme in ("https", "http") and parsed_obj.hostname:
                    puerto_str = f":{parsed_obj.port}" if parsed_obj.port else ""
                    ESTADO["objetivo"] = f"{parsed_obj.scheme}://{parsed_obj.hostname}{puerto_str}"
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(b'{"status": "ok"}')
            return

        if parsed.path == "/api/ejecutar":
            if ESTADO["ejecutando"]:
                self.send_response(409)
                self.end_headers()
                self.wfile.write(b'{"error": "Ya hay una prueba en ejecucion"}')
                return

            tipo = params.get("tipo", ["sobreventa"])[0]
            volumen = str(max(1000, min(int(params.get("volumen", ["250000"])[0]), 500000)))
            vus_int = max(1, min(int(params.get("vus", ["200"])[0]), 2000))
            vus = str(vus_int)
            obj = ESTADO["objetivo"]

            comandos = {
                "sobreventa": ["python3", "pruebas/sobreventa.py", "--url", obj, "--clientes", str(min(vus_int, 300))],
                "bots": ["python3", "pruebas/bots.py", "--url", obj],
                "carga": ["k6", "run", "-e", f"BASE={obj}", "-e", f"VUS={vus}", "pruebas/carga.js"],
                "latencia": ["python3", "pruebas/latencia.py", "--url", obj, "--clientes", "100", "--ritmo", "50"],
                "masiva_custom": ["k6", "run", "-e", f"BASE={obj}", "-e", f"VOLUMEN={volumen}", "-e", f"VUS={vus}", "pruebas/carga_masiva_250k.js"],
            }
            cmd_argv = comandos.get(tipo, comandos["sobreventa"])
            ejecutar_comando_fondo(f"{tipo} ({volumen} personas)", cmd_argv)

            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(b'{"status": "ok"}')
        else:
            self.send_response(404)
            self.end_headers()

    def log_message(self, format, *args):
        pass


if __name__ == "__main__":
    leer_metricas_k6()
    servidor = http.server.ThreadingHTTPServer(("0.0.0.0", PUERTO), Handler)
    cert_path = os.environ.get("DASHBOARD_TLS_CERT", "certificados/certificado.pem")
    key_path = os.environ.get("DASHBOARD_TLS_KEY", "certificados/clave.pem")
    ctx_tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx_tls.minimum_version = ssl.TLSVersion.TLSv1_3
    ctx_tls.load_cert_chain(certfile=cert_path, keyfile=key_path)
    servidor.socket = ctx_tls.wrap_socket(servidor.socket, server_side=True)
    print(f"Dashboard Web del Atacante iniciado con TLS 1.3 en el puerto {PUERTO}")
    servidor.serve_forever()
