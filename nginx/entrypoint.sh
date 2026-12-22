#!/bin/sh
set -eu

CERT_DIR="/etc/nginx/certs"
KEY_FILE="${CERT_DIR}/clave.pem"
CERT_FILE="${CERT_DIR}/certificado.pem"

if [ ! -f "${KEY_FILE}" ] || [ ! -f "${CERT_FILE}" ]; then
  SAN="DNS:localhost,DNS:tiquetera.local,IP:127.0.0.1,IP:10.0.2.2"
  if [ -n "${CERT_SAN_IP:-}" ]; then
    SAN="${SAN},IP:${CERT_SAN_IP}"
  fi
  openssl req -x509 -nodes -days 365 -newkey rsa:2048 \
    -keyout "${KEY_FILE}" \
    -out "${CERT_FILE}" \
    -subj "/C=PE/ST=Madre de Dios/L=Puerto Maldonado/O=Tiquetera UNAMAD/CN=tiquetera.local" \
    -addext "subjectAltName=${SAN}"
  chmod 600 "${KEY_FILE}"
fi

exec "$@"
