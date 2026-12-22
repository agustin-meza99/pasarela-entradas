#!/bin/bash
set -e

# ==============================================================================
# Vultr Startup Script: Atacante / Generador de Carga (Ubuntu 24.04 LTS)
# Optimiza kernel TCP, instala k6, Python httpx y clona el repositorio.
# ==============================================================================

export DEBIAN_FRONTEND=noninteractive

echo ">>> 1. Actualizando sistema y paquetes de red..."
apt-get update && apt-get upgrade -y
apt-get install -y curl git ufw htop tmux python3 python3-pip python3-venv ca-certificates gnupg jq docker.io docker-compose

echo ">>> 2. Configurando Firewall UFW..."
ufw default deny incoming
ufw default allow outgoing
ufw allow 22/tcp    # SSH
ufw allow 5665/tcp  # k6 Web Dashboard en vivo
ufw --force enable

echo ">>> 3. Optimizando Kernel Linux para Concurrencia Extrema..."
cat << 'EOF' > /etc/sysctl.d/99-high-concurrency.conf
# Capacidad maxima de descriptores de socket
fs.file-max = 2097152

# Rango completo de puertos efimeros locales
net.ipv4.ip_local_port_range = 1024 65535

# Reuso rapido de sockets en estado TIME_WAIT
net.ipv4.tcp_tw_reuse = 1

# Colas de conexion del kernel
net.core.somaxconn = 65535
net.ipv4.tcp_max_syn_backlog = 65535
net.core.netdev_max_backlog = 65535
EOF

sysctl --system

# Limites de descriptores de archivo por proceso
cat << 'EOF' >> /etc/security/limits.conf
* soft nofile 65535
* hard nofile 65535
root soft nofile 65535
root hard nofile 65535
EOF

ulimit -n 65535

echo ">>> 4. Instalando k6 oficial para Ubuntu 24.04 (Noble)..."
install -m 0755 -d /etc/apt/keyrings
curl --proto '=https' --tlsv1.2 -fsSL https://dl.k6.io/key.gpg | gpg --dearmor -o /etc/apt/keyrings/k6-archive-keyring.gpg
chmod a+r /etc/apt/keyrings/k6-archive-keyring.gpg

echo "deb [signed-by=/etc/apt/keyrings/k6-archive-keyring.gpg] https://dl.k6.io/deb stable main" \
    | tee /etc/apt/sources.list.d/k6.list > /dev/null

apt-get update
apt-get install -y k6

echo ">>> 5. Clonando repositorio del proyecto..."
cd /root
if [[ -d "/root/pasarela-entradas" ]]; then
    cd /root/pasarela-entradas
    git fetch origin
    git reset --hard origin/main
else
    git clone https://github.com/agustin-meza99/pasarela-entradas.git
    cd /root/pasarela-entradas
fi

echo ">>> 6. Configurando entorno virtual Python con httpx..."
python3 -m venv .venv
source .venv/bin/activate
pip install --only-binary :all: --upgrade pip
pip install --only-binary :all: httpx==0.28.1

# Instalar httpx a nivel global para el dashboard
python3 -m pip install --only-binary :all: httpx==0.28.1 --break-system-packages 2>/dev/null || true

echo ">>> 7. Generando certificado TLS 1.3 para el Dashboard Atacante..."
ATTACKER_IP="$(curl --proto '=https' --tlsv1.2 -s https://ifconfig.me || true)"
mkdir -p /root/pasarela-entradas/certificados
if [[ ! -f /root/pasarela-entradas/certificados/clave.pem ]]; then
    SAN="DNS:localhost,IP:127.0.0.1"
    if [[ -n "${ATTACKER_IP}" ]]; then
        SAN="${SAN},IP:${ATTACKER_IP}"
    fi
    openssl req -x509 -nodes -days 365 -newkey rsa:2048 \
        -keyout /root/pasarela-entradas/certificados/clave.pem \
        -out /root/pasarela-entradas/certificados/certificado.pem \
        -subj "/C=PE/ST=Madre de Dios/L=Puerto Maldonado/O=Tiquetera Atacante/CN=atacante.local" \
        -addext "subjectAltName=${SAN}"
    chmod 600 /root/pasarela-entradas/certificados/clave.pem
fi

echo ">>> 8. Configurando e iniciando el Dashboard Web del Atacante como servicio Systemd..."
cat << EOF > /etc/systemd/system/tiquetera-dashboard.service
[Unit]
Description=Dashboard Web de Pruebas de Carga Tiquetera (TLS 1.3)
After=network.target

[Service]
Type=simple
User=root
WorkingDirectory=/root/pasarela-entradas
Environment=BASE=${BASE:-https://ticketperu.duckdns.org}
Environment=ATTACKER_IP=${ATTACKER_IP}
Environment=DASHBOARD_TLS_CERT=/root/pasarela-entradas/certificados/certificado.pem
Environment=DASHBOARD_TLS_KEY=/root/pasarela-entradas/certificados/clave.pem
ExecStart=/usr/bin/python3 /root/pasarela-entradas/scripts/servidor_dashboard_atacante.py
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now tiquetera-dashboard

echo "=========================================================================="
echo ">>> Atacante / Generador de Carga listo en https://${ATTACKER_IP}:5665"
echo "=========================================================================="
