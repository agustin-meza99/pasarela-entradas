// Prueba de Estrés Real con k6 (parametrizable por RPS y VUs desde el Dashboard)
// Demuestra el comportamiento real del sistema bajo alta concurrencia:
// 1. La Sala de Espera Virtual (Redis) absorbe y encola peticiones sin saturar PostgreSQL.
// 2. Solo los compradores admitidos reservan manteniendo latencia p95 < 300 ms (RNF-02).
// 3. Si ANTIBOTS=1 está activo, el limitador en Redis frena ráfagas con HTTP 429 (RNF-05).

import http from "k6/http";
import { check, sleep, fail } from "k6";
import { Trend, Counter } from "k6/metrics";

const BASE = __ENV.BASE || "https://ticketperu.duckdns.org";
const EVENTO = Number(__ENV.EVENTO || 1);
const MAX_VUS = Math.max(50, Math.min(Number(__ENV.VUS || 1000), 10000));
const TARGET_RPS = Math.max(50, Math.min(Number(__ENV.RPS || MAX_VUS), 10000));
const START_RPS = Math.max(25, Math.round(TARGET_RPS / 10));
const PRE_VUS = Math.min(500, MAX_VUS);

// Métricas reales de auditoría RNF
const reservaMs = new Trend("reserva_ms", true);
const salaEsperaMs = new Trend("sala_espera_ms", true);
const admitidosOk = new Counter("clientes_admitidos");
const reservasOk = new Counter("reservas_completadas");
const reservasConflicto = new Counter("conflictos_409");
const bloqueosDDoS = new Counter("bloqueos_ddos_429");

export const options = {
  scenarios: {
    avalancha_sala_espera: {
      executor: "ramping-arrival-rate",
      startRate: START_RPS,
      timeUnit: "1s",
      preAllocatedVUs: PRE_VUS,
      maxVUs: MAX_VUS,
      stages: [
        { duration: "10s", target: Math.round(TARGET_RPS / 2) },
        { duration: "20s", target: TARGET_RPS },
        { duration: "10s", target: START_RPS },
      ],
    },
  },
  thresholds: {
    reserva_ms: ["p(95)<300"],
    http_req_failed: ["rate<0.15"],
  },
};

const jsonHeaders = { headers: { "Content-Type": "application/json" } };

export function setup() {
  const cfg = http.get(`${BASE}/api/config`);
  check(cfg, { "Servidor en línea": (r) => r.status === 200 });
  if (cfg.status !== 200) fail(`Servidor no responde en ${BASE}`);

  const resAsientos = http.get(`${BASE}/api/eventos/${EVENTO}/asientos`);
  const asientos = resAsientos.json();
  const libres = Array.isArray(asientos) ? asientos.filter((a) => a.estado === "libre").map((a) => a.id) : [];

  return { modo: cfg.json().modo, asientosLibres: libres.length > 0 ? libres : [1] };
}

export default function cargaMasiva(data) {
  const t0 = Date.now();
  const rEntrar = http.post(`${BASE}/api/sala/entrar`, null, jsonHeaders);

  if (rEntrar.status === 429) {
    bloqueosDDoS.add(1);
    return;
  }

  if (rEntrar.status !== 200) {
    return;
  }

  const ticket = rEntrar.json().ticket;

  let pase = null;
  for (let i = 0; i < 15; i++) {
    sleep(0.5);
    const rEstado = http.get(`${BASE}/api/sala/${ticket}`);
    if (rEstado.status === 200 && rEstado.json().estado === "admitido") {
      pase = rEstado.json().pase;
      salaEsperaMs.add(Date.now() - t0);
      admitidosOk.add(1);
      break;
    }
  }

  if (pase && data.asientosLibres.length > 0) {
    const asientoId = data.asientosLibres[Math.floor(Math.random() * data.asientosLibres.length)];
    const cabeceras = {
      "Content-Type": "application/json",
      "X-Pase": pase,
    };

    const resReserva = http.post(
      `${BASE}/api/reservas`,
      JSON.stringify({ asiento_id: asientoId }),
      { headers: cabeceras, tags: { paso: "reserva_critica" } }
    );

    if (resReserva.status === 201) {
      reservaMs.add(resReserva.timings.duration);
      reservasOk.add(1);
      http.del(`${BASE}/api/reservas/${asientoId}`, null, { headers: cabeceras });
    } else if (resReserva.status === 409) {
      reservasConflicto.add(1);
    }
  }

  sleep(0.5);
}

export function handleSummary(datos) {
  const m = datos.metrics;
  const p95Res = m.reserva_ms ? m.reserva_ms.values["p(95)"] : null;
  const p95Http = m.http_req_duration ? m.http_req_duration.values["p(95)"] : null;
  const p99Http = m.http_req_duration ? m.http_req_duration.values["p(99)"] : null;
  const linea = (t) => `  ${t}\n`;

  let salida = "\n" + "=".repeat(64) + "\n";
  salida += `  REPORTE REAL DE ESTRÉS k6 · ${TARGET_RPS} req/s objetivo (${MAX_VUS} VUs máx.)\n`;
  salida += "=".repeat(64) + "\n";
  salida += linea(`Total Peticiones Reales:      ${m.http_reqs ? m.http_reqs.values.count : 0}`);
  salida += linea(`Tasa Real Sostenida:          ${m.http_reqs ? m.http_reqs.values.rate.toFixed(1) : 0} req/seg`);
  salida += linea(`Clientes Admitidos por Cola:  ${m.clientes_admitidos ? m.clientes_admitidos.values.count : 0}`);
  salida += linea(`Reservas Exitosas (201):      ${m.reservas_completadas ? m.reservas_completadas.values.count : 0}`);
  salida += linea(`Conflictos Evitados (409):    ${m.conflictos_409 ? m.conflictos_409.values.count : 0}`);
  salida += linea(`Bloqueos Antibot/DDoS (429):  ${m.bloqueos_ddos_429 ? m.bloqueos_ddos_429.values.count : 0}`);
  if (p95Http !== null) {
    salida += linea(`Latencia HTTP Global p95/p99: ${p95Http.toFixed(1)} ms / ${p99Http ? p99Http.toFixed(1) : "0.0"} ms`);
  }
  if (p95Res !== null) {
    salida += linea(`Latencia p95 de Reserva:      ${p95Res.toFixed(1)} ms  (Límite RNF-02: 300 ms)`);
    salida += linea(`EVALUACIÓN RNF-02:            ${p95Res < 300 ? "CUMPLE SATISFACTORIAMENTE" : "DEGRADADO"}`);
  }
  salida += "=".repeat(64) + "\n";

  return {
    stdout: salida,
    "resultados/k6.json": JSON.stringify(datos, null, 2),
  };
}
