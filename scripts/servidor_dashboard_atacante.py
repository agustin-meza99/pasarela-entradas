#!/usr/bin/env python3
"""Servidor Web Dashboard en Tiempo Real para el Atacante (Puerto 5665, TLS 1.3).

Permite:
- Configurar dinámicamente la URL / IP objetivo.
- Elegir perfiles reales de concurrencia k6 (500 a 10,000 req/s y VUs reales).
- Ejecutar pruebas RNF con telemetría real parseada en vivo (sin valores inventados).
"""
import http.server
import json
import os
import re
import socket
import ssl
import subprocess
import threading
import time
import urllib.parse

PUERTO = 5665
OBJETIVO_DEFAULT = os.environ.get("BASE", "https://ticketperu.duckdns.org")
LIMITE_ANTIBOTS_DEFAULT = int(os.environ.get("LIMITE_PETICIONES", "120"))


def detectar_ip_local():
    ip_env = os.environ.get("ATTACKER_IP", "").strip()
    if ip_env:
        return ip_env
    try:
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
            s.connect(("1.1.1.1", 80))
            return s.getsockname()[0]
    except OSError:
        return "localhost"


IP_ATACANTE = detectar_ip_local()

ESTADO = {
    "ejecutando": False,
    "prueba_actual": None,
    "atacante_ip": IP_ATACANTE,
    "objetivo": OBJETIVO_DEFAULT,
    "salida_consola": "Listo para iniciar pruebas...\nObjetivo configurado: " + OBJETIVO_DEFAULT,
    "ultima_actualizacion": time.strftime("%Y-%m-%d %H:%M:%S"),
    "metricas": {
        "p50": None,
        "p90": None,
        "p95": None,
        "p99": None,
        "reqs_total": 0,
        "sobreventa_texto": "--",
        "bloqueo_texto": "--",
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
                fuente_lat = m.get("reserva_ms") or m.get("http_req_duration") or {}
                vals = fuente_lat.get("values", {})
                if vals:
                    ESTADO["metricas"]["p50"] = round(vals.get("med", 0.0), 2)
                    ESTADO["metricas"]["p90"] = round(vals.get("p(90)", 0.0), 2)
                    ESTADO["metricas"]["p95"] = round(vals.get("p(95)", 0.0), 2)
                    ESTADO["metricas"]["p99"] = round(vals.get("p(99)", 0.0), 2)
                if "http_reqs" in m:
                    ESTADO["metricas"]["reqs_total"] = int(m["http_reqs"].get("values", {}).get("count", 0))
                m_bloq = m.get("bloqueos_429") or m.get("bloqueos_ddos_429")
                if m_bloq:
                    bloq = int(m_bloq.get("values", {}).get("count", 0))
                    if bloq > 0:
                        ESTADO["metricas"]["bloqueo_texto"] = f"{bloq:,} bloq. (429)"
        except Exception:
            pass


def actualizar_metricas_desde_salida(tipo, salida):
    if tipo in ("carga", "masiva_custom"):
        leer_metricas_k6()
        # Respaldo directo desde la salida estándar de k6 si k6.json no trajo algún valor
        m_tot = re.search(r"Total Peticiones Reales:\s+(\d+)", salida)
        m_bloq = re.search(r"Bloqueos[^:]*\(429\):\s+(\d+)", salida)
        m_res = re.search(r"Reservas (?:conseguidas|Exitosas[^:]*):\s+(\d+)", salida)
        m_p95 = re.search(r"(?:p95 de la reserva|Latencia p95 de Reserva):\s+([\d.]+)\s+ms", salida)
        if ESTADO["metricas"]["reqs_total"] == 0:
            if m_tot:
                ESTADO["metricas"]["reqs_total"] = int(m_tot.group(1))
            elif m_bloq or m_res:
                ESTADO["metricas"]["reqs_total"] = (int(m_bloq.group(1)) if m_bloq else 0) + (int(m_res.group(1)) if m_res else 0)
        if ESTADO["metricas"]["p95"] is None and m_p95:
            ESTADO["metricas"]["p95"] = round(float(m_p95.group(1)), 2)
        if m_bloq and int(m_bloq.group(1)) > 0:
            ESTADO["metricas"]["bloqueo_texto"] = f"{int(m_bloq.group(1)):,} bloq. (429)"
        return

    if tipo == "sobreventa":
        m201 = re.search(r"201 Reservado:\s+(\d+)", salida)
        m409 = re.search(r"409 Ya no disponible:\s+(\d+)", salida)
        if m201:
            exitos = int(m201.group(1))
            conflictos = int(m409.group(1)) if m409 else 0
            ESTADO["metricas"]["reqs_total"] = exitos + conflictos
            if exitos == 1:
                ESTADO["metricas"]["sobreventa_texto"] = "0.00 % (CUMPLE)"
            elif exitos > 1:
                pct = ((exitos - 1) / exitos) * 100.0
                ESTADO["metricas"]["sobreventa_texto"] = f"{pct:.2f} % ({exitos} ganadores)"
            else:
                ESTADO["metricas"]["sobreventa_texto"] = "Sin reservas (revisar)"

    elif tipo == "latencia":
        m_resp = re.search(r"Respuestas medidas:\s+(\d+)", salida)
        m_p95 = re.search(r"p95:\s+([\d.]+)\s+ms", salida)
        m_p99 = re.search(r"p99:\s+([\d.]+)\s+ms", salida)
        if m_resp:
            ESTADO["metricas"]["reqs_total"] = int(m_resp.group(1))
        if m_p95:
            ESTADO["metricas"]["p95"] = round(float(m_p95.group(1)), 2)
        if m_p99:
            ESTADO["metricas"]["p99"] = round(float(m_p99.group(1)), 2)

    elif tipo == "bots":
        m200 = re.search(r"Pasaron \(200\):\s+(\d+)", salida)
        m429 = re.search(r"Bloqueadas \(429\):\s+(\d+)\s+\(([\d.]+)\s*%\)", salida)
        if m200 and m429:
            pasaron = int(m200.group(1))
            bloq = int(m429.group(1))
            ESTADO["metricas"]["reqs_total"] = pasaron + bloq
            ESTADO["metricas"]["bloqueo_texto"] = f"{m429.group(2)} % ({bloq} bloq.)"


def ejecutar_comando_fondo(tipo, nombre, comando_argv):
    global ESTADO
    ESTADO["ejecutando"] = True
    ESTADO["prueba_actual"] = nombre
    ESTADO["salida_consola"] = f">>> Iniciando {nombre} contra {ESTADO['objetivo']}...\n"
    ESTADO["ultima_actualizacion"] = time.strftime("%Y-%m-%d %H:%M:%S")
    # Reiniciar tarjetas KPI para no mezclar resultados de una prueba anterior
    ESTADO["metricas"] = {
        "p50": None,
        "p90": None,
        "p95": None,
        "p99": None,
        "reqs_total": 0,
        "sobreventa_texto": "--",
        "bloqueo_texto": "--",
    }

    def run():
        global ESTADO
        try:
            workdir = "/root/pasarela-entradas" if os.path.isdir("/root/pasarela-entradas") else os.getcwd()
            os.makedirs(os.path.join(workdir, "resultados"), exist_ok=True)
            k6_json = os.path.join(workdir, "resultados", "k6.json")
            if tipo in ("carga", "masiva_custom") and os.path.exists(k6_json):
                os.remove(k6_json)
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
            actualizar_metricas_desde_salida(tipo, "".join(lineas))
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
    .card-val { font-size: 1.5rem; font-weight: 900; margin-top: 0.5rem; color: #38bdf8; }

    .terminal-box { background: #000; border: 1px solid #1f2937; border-radius: 8px; padding: 1rem; margin-bottom: 1.5rem; }
    pre { margin: 0; font-family: monospace; font-size: 0.8rem; color: #10b981; max-height: 360px; overflow-y: auto; white-space: pre-wrap; word-break: break-all; }
  </style>
</head>
<body>
  <div class="container">
    <div class="header">
      <div>
        <div class="title">Centro de Control de Pruebas de Carga & RNF (Métricas Reales)</div>
        <div style="color: #94a3b8; font-size: 0.85rem; margin-top: 0.2rem;">Atacante: <code id="ipAtacante">detectando...</code></div>
      </div>
      <div id="statusBadge" class="status-badge status-idle">EN ESPERA</div>
    </div>

    <div class="panel-form">
      <div class="form-grid">
        <div class="form-group" style="grid-column: span 2;">
          <label for="inputTarget">Servidor Objetivo:</label>
          <input type="text" id="inputTarget" class="form-control" value="" />
        </div>
        <div class="form-group">
          <label for="selectRps">Perfil Real de Estrés k6 (RPS):</label>
          <select id="selectRps" class="form-control" onchange="sincronizarVUs()">
            <option value="500">500 req/s (Carga Base · 500 VUs)</option>
            <option value="1000" selected>1,000 req/s (Pico Medio · 1,000 VUs)</option>
            <option value="2500">2,500 req/s (Alta Concurrencia · 2,500 VUs)</option>
            <option value="5000">5,000 req/s (Estrés Fuerte · 5,000 VUs)</option>
            <option value="10000">10,000 req/s (Estrés Máximo 1 Nodo · 10,000 VUs)</option>
          </select>
        </div>
        <div class="form-group">
          <label for="inputVUs">VUs Máximos k6 (Reales):</label>
          <input type="number" id="inputVUs" class="form-control" value="1000" min="50" max="10000" />
        </div>
        <div class="form-group">
          <button class="btn-apply" onclick="guardarConfig()">Fijar Parámetros</button>
        </div>
      </div>
    </div>

    <div class="actions">
      <button class="btn btn-red" onclick="disparar('sobreventa')">1. Disparar Sobreventa (RNF-03)</button>
      <button class="btn" onclick="disparar('bots')">2. Test Antibots (RNF-05)</button>
      <button class="btn" onclick="disparar('carga')">3. Carga k6 Personalizada</button>
      <button class="btn" onclick="disparar('latencia')">4. Test Latencia (Percentiles)</button>
      <button class="btn btn-mass" onclick="disparar('masiva_custom')">5. Estrés Real k6 (Perfil)</button>
    </div>

    <div class="cards">
      <div class="card">
        <div class="card-title">Peticiones Reales Medidas</div>
        <div class="card-val" id="valReqs">0</div>
      </div>
      <div class="card">
        <div class="card-title">Latencia p95 (Meta &lt; 300ms)</div>
        <div class="card-val" id="valP95" style="color: #10b981;">--</div>
      </div>
      <div class="card">
        <div class="card-title">Sobreventa Real (RNF-03)</div>
        <div class="card-val" id="valSobreventa" style="color: #10b981;">--</div>
      </div>
      <div class="card">
        <div class="card-title">Latencia p99 / Bloqueo 429</div>
        <div class="card-val" id="valP99" style="color: #fbbf24;">--</div>
      </div>
    </div>

    <div class="terminal-box">
      <div style="font-size: 0.75rem; color: #9ca3af; margin-bottom: 0.5rem; font-weight: bold; text-transform: uppercase;">Salida de Terminal en Vivo:</div>
      <pre id="consola">Esperando ejecución...</pre>
    </div>
  </div>

  <script>
    let objetivoCargado = false;
    let ultimaConsola = "";

    function sincronizarVUs() {
      const rps = document.getElementById('selectRps').value;
      document.getElementById('inputVUs').value = rps;
    }

    async function actualizar() {
      try {
        const res = await fetch('/api/estado');
        const data = await res.json();

        document.getElementById('ipAtacante').textContent = data.atacante_ip || 'localhost';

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

        const consola = document.getElementById('consola');
        if (data.salida_consola !== ultimaConsola) {
          const estaAbajo = (consola.scrollHeight - consola.scrollTop - consola.clientHeight) < 40;
          consola.textContent = data.salida_consola;
          ultimaConsola = data.salida_consola;
          if (estaAbajo) {
            consola.scrollTop = consola.scrollHeight;
          }
        }

        document.getElementById('valReqs').textContent = Number(data.metricas.reqs_total || 0).toLocaleString('es-PE');
        document.getElementById('valP95').textContent = data.metricas.p95 !== null ? data.metricas.p95 + ' ms' : '--';
        document.getElementById('valSobreventa').textContent = data.metricas.sobreventa_texto || '--';
        if (data.metricas.bloqueo_texto && data.metricas.bloqueo_texto !== '--') {
          document.getElementById('valP99').textContent = data.metricas.bloqueo_texto;
        } else if (data.metricas.p99 !== null) {
          document.getElementById('valP99').textContent = data.metricas.p99 + ' ms';
        } else {
          document.getElementById('valP99').textContent = '--';
        }
      } catch (e) {}
    }

    async function guardarConfig() {
      const obj = document.getElementById('inputTarget').value.trim();
      await fetch('/api/objetivo?url=' + encodeURIComponent(obj), { method: 'POST' });
      actualizar();
    }

    async function disparar(tipo) {
      await guardarConfig();
      const rps = document.getElementById('selectRps').value;
      const vus = document.getElementById('inputVUs').value;
      await fetch(`/api/ejecutar?tipo=${tipo}&rps=${rps}&vus=${vus}`, { method: 'POST' });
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
            rps_int = max(50, min(int(params.get("rps", ["1000"])[0]), 10000))
            vus_int = max(10, min(int(params.get("vus", ["1000"])[0]), 10000))
            rps = str(rps_int)
            vus = str(vus_int)
            obj = ESTADO["objetivo"]

            comandos = {
                "sobreventa": ["python3", "pruebas/sobreventa.py", "--url", obj, "--clientes", str(min(vus_int, 300))],
                "bots": ["python3", "pruebas/bots.py", "--url", obj, "--limite", str(LIMITE_ANTIBOTS_DEFAULT)],
                "carga": ["k6", "run", "-e", f"BASE={obj}", "-e", f"VUS={vus}", "pruebas/carga.js"],
                "latencia": ["python3", "pruebas/latencia.py", "--url", obj, "--clientes", "100", "--ritmo", "50"],
                "masiva_custom": ["k6", "run", "-e", f"BASE={obj}", "-e", f"RPS={rps}", "-e", f"VUS={vus}", "pruebas/carga_masiva_250k.js"],
            }
            cmd_argv = comandos.get(tipo, comandos["sobreventa"])
            etiqueta = f"{tipo} ({rps} req/s · {vus} VUs)" if tipo == "masiva_custom" else f"{tipo} ({vus} VUs)" if tipo == "carga" else tipo
            ejecutar_comando_fondo(tipo, etiqueta, cmd_argv)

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
    servidor = http.server.ThreadingHTTPServer(("0.0.0.0", PUERTO), Handler)
    cert_path = os.environ.get("DASHBOARD_TLS_CERT", "certificados/certificado.pem")
    key_path = os.environ.get("DASHBOARD_TLS_KEY", "certificados/clave.pem")
    ctx_tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx_tls.minimum_version = ssl.TLSVersion.TLSv1_3
    ctx_tls.load_cert_chain(certfile=cert_path, keyfile=key_path)
    servidor.socket = ctx_tls.wrap_socket(servidor.socket, server_side=True)
    print(f"Dashboard Web del Atacante iniciado con TLS 1.3 en el puerto {PUERTO}")
    servidor.serve_forever()
