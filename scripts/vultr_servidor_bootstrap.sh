#!/bin/bash
set -e

# ==============================================================================
# Vultr Startup Script: Servidor Tiquetera (Ubuntu 24.04 LTS)
# Instala Docker, configura firewall UFW, clona el repositorio y levanta la app.
# ==============================================================================

export DEBIAN_FRONTEND=noninteractive

echo ">>> 1. Actualizando sistema y paquetes base..."
apt-get update && apt-get upgrade -y
apt-get install -y curl git ufw fail2ban ca-certificates gnupg jq

echo ">>> 2. Configurando Firewall UFW..."
ufw default deny incoming
ufw default allow outgoing
ufw allow 22/tcp    # SSH
ufw allow 80/tcp    # HTTP
ufw allow 443/tcp   # HTTPS TLS 1.3
ufw allow 8000/tcp  # Tiquetera Go / Web
ufw allow 8443/tcp  # HTTPS TLS 1.3 alternativo
ufw --force enable

echo ">>> 2b. Optimizando Kernel Linux para alta concurrencia..."
cat << 'EOF' > /etc/sysctl.d/99-tiquetera-concurrency.conf
fs.file-max = 2097152
net.ipv4.ip_local_port_range = 1024 65535
net.ipv4.tcp_tw_reuse = 1
net.core.somaxconn = 65535
net.ipv4.tcp_max_syn_backlog = 65535
net.core.netdev_max_backlog = 65535
EOF
sysctl --system

echo ">>> 3. Instalando Docker oficial para Ubuntu 24.04 (Noble)..."
install -m 0755 -d /etc/apt/keyrings
curl --proto '=https' --tlsv1.2 -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
chmod a+r /etc/apt/keyrings/docker.asc

echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu noble stable" \
    | tee /etc/apt/sources.list.d/docker.list > /dev/null

apt-get update
apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin

systemctl enable --now docker

echo ">>> 4. Clonando repositorio del proyecto..."
cd /root
if [[ -d "/root/pasarela-entradas" ]]; then
    cd /root/pasarela-entradas
    git fetch origin
    git reset --hard origin/main
else
    git clone https://github.com/agustin-meza99/pasarela-entradas.git
    cd /root/pasarela-entradas
fi

echo ">>> 5. Configurando variables de entorno de produccion (.env)..."
PUBLIC_IP="$(curl --proto '=https' --tlsv1.2 -s https://ifconfig.me || true)"
if [[ ! -f .env ]]; then
    PG_PASS="$(openssl rand -hex 16)"
    REDIS_PASS="$(openssl rand -hex 16)"
    ADM_PASS="$(openssl rand -hex 16)"
    HMAC_SECRET="$(openssl rand -hex 32)"
    cat << EOF > .env
POSTGRES_USER=postgres
POSTGRES_PASSWORD=${PG_PASS}
POSTGRES_DB=pasarela
DATABASE_URL=postgresql://postgres:${PG_PASS}@db:5432/pasarela?sslmode=disable
REDIS_PASSWORD=${REDIS_PASS}
REDIS_URL=redis://:${REDIS_PASS}@redis:6379/0
CERT_SAN_IP=${PUBLIC_IP}
MODO_RESERVA=sala
RESERVA_MINUTOS=5
PASE_MINUTOS=15
MAX_ENTRADAS_POR_CLIENTE=6
SALA_ADMITIDOS_POR_SEG=50
ANTIBOTS=1
LIMITE_PETICIONES=120
VENTANA_SEGUNDOS=10
POOL_MAX=50
POOL_TIMEOUT=5.0
PAGO_LATENCIA_MS=200
ADMIN_CLAVE=${ADM_PASS}
SECRETO=${HMAC_SECRET}
PUERTO=8000
PROVEEDOR_PAGO=culqi
CULQI_PUBLIC_KEY=${CULQI_PUBLIC_KEY:-}
CULQI_SECRET_KEY=${CULQI_SECRET_KEY:-}
EOF
    chmod 600 .env
fi

echo ">>> 6. Desplegando Postgres, Redis, Nginx TLS 1.3 y Backend Go con Docker Compose..."
docker compose down -v 2>/dev/null || true
docker compose up -d --build

echo ">>> 7. Sembrando evento y sectores oficiales de Paulo Londra..."
sleep 4
docker compose exec -T db psql -U postgres -d pasarela < sql/seed_paulo_londra.sql

echo "=========================================================================="
echo ">>> Servidor Tiquetera desplegado con exito en https://${PUBLIC_IP}"
echo "=========================================================================="
