package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	redisKeyUltimoTurno   = "tiquetera:sala:ultimo_turno"
	redisKeyAdmitidoHasta = "tiquetera:sala:admitido_hasta"
	redisKeyTickLock      = "tiquetera:sala:tick_lock"
	redisPrefixTicket     = "tiquetera:sala:ticket:"
	redisPrefixRateLimit  = "tiquetera:rl:"
	redisTicketTTL        = 30 * time.Minute
	redisOpTimeout        = 2 * time.Second
)

// luaAvanzarSala avanza admitido_hasta de forma atómica sin superar ultimo_turno,
// usando un lock distribuido corto para que solo una réplica avance por tick.
var luaAvanzarSala = redis.NewScript(`
local lockKey = KEYS[1]
local ultimoKey = KEYS[2]
local admitidoKey = KEYS[3]
local lote = tonumber(ARGV[1])
local lockMs = tonumber(ARGV[2])

if redis.call("SET", lockKey, "1", "NX", "PX", lockMs) == false then
  return 0
end

local ultimo = tonumber(redis.call("GET", ultimoKey) or "0")
local admitido = tonumber(redis.call("GET", admitidoKey) or "0")
if admitido < ultimo then
  admitido = admitido + lote
  if admitido > ultimo then
    admitido = ultimo
  end
  redis.call("SET", admitidoKey, admitido)
end
return admitido
`)

// luaRateLimit aplica ventana deslizante atómica por IP usando Sorted Set.
var luaRateLimit = redis.NewScript(`
local key = KEYS[1]
local ahoraMs = tonumber(ARGV[1])
local ventanaMs = tonumber(ARGV[2])
local maximo = tonumber(ARGV[3])
local miembro = ARGV[4]

redis.call("ZREMRANGEBYSCORE", key, "-inf", ahoraMs - ventanaMs)
local actual = redis.call("ZCARD", key)

if actual >= maximo then
  local masViejo = redis.call("ZRANGE", key, 0, 0, "WITHSCORES")
  local esperaSeg = 1
  if masViejo[2] then
    local restanteMs = ventanaMs - (ahoraMs - tonumber(masViejo[2]))
    esperaSeg = math.floor(restanteMs / 1000)
    if esperaSeg < 1 then
      esperaSeg = 1
    end
  end
  return {0, esperaSeg}
end

redis.call("ZADD", key, ahoraMs, miembro)
redis.call("PEXPIRE", key, ventanaMs)
return {1, 0}
`)

// SalaEsperaRedis implementa GestorSala sobre Redis para permitir múltiples réplicas stateless de Go.
type SalaEsperaRedis struct {
	rdb             *redis.Client
	admitidosPorSeg int
	segundosPase    int64
	secreto         []byte
}

func NuevaSalaEsperaRedis(rdb *redis.Client, admitidosPorSeg, minutosPase int, secreto string) *SalaEsperaRedis {
	return &SalaEsperaRedis{
		rdb:             rdb,
		admitidosPorSeg: admitidosPorSeg,
		segundosPase:    int64(minutosPase * 60),
		secreto:         []byte(secreto),
	}
}

func (s *SalaEsperaRedis) firmar(base string) string {
	mac := hmac.New(sha256.New, s.secreto)
	mac.Write([]byte(base))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

func (s *SalaEsperaRedis) EmitirPase(ticket string) string {
	expira := time.Now().Unix() + s.segundosPase
	base := fmt.Sprintf("%s.%d", ticket, expira)
	return fmt.Sprintf("%s.%s", base, s.firmar(base))
}

func (s *SalaEsperaRedis) ValidarPase(pase string) string {
	partes := strings.Split(pase, ".")
	if len(partes) != 3 {
		return ""
	}
	ticket, expiraStr, firma := partes[0], partes[1], partes[2]
	expira, err := strconv.ParseInt(expiraStr, 10, 64)
	if err != nil {
		return ""
	}
	esperada := s.firmar(fmt.Sprintf("%s.%s", ticket, expiraStr))
	if !hmac.Equal([]byte(firma), []byte(esperada)) || expira < time.Now().Unix() {
		return ""
	}
	return ticket
}

func (s *SalaEsperaRedis) Entrar() (string, int64) {
	ctx, cancel := context.WithTimeout(context.Background(), redisOpTimeout)
	defer cancel()

	turno, err := s.rdb.Incr(ctx, redisKeyUltimoTurno).Result()
	if err != nil {
		return "", 0
	}

	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		b = []byte(fmt.Sprintf("%09d", turno))
	}
	ticket := hex.EncodeToString(b)

	_ = s.rdb.Set(ctx, redisPrefixTicket+ticket, turno, redisTicketTTL).Err()
	admitido, _ := s.rdb.Get(ctx, redisKeyAdmitidoHasta).Int64()

	return ticket, max(turno-admitido, 0)
}

func (s *SalaEsperaRedis) Consultar(ticket string) *EstadoSala {
	ctx, cancel := context.WithTimeout(context.Background(), redisOpTimeout)
	defer cancel()

	turno, err := s.rdb.Get(ctx, redisPrefixTicket+ticket).Int64()
	if err != nil {
		return nil
	}

	admitido, _ := s.rdb.Get(ctx, redisKeyAdmitidoHasta).Int64()
	if turno <= admitido {
		_ = s.rdb.Del(ctx, redisPrefixTicket+ticket).Err()
		pase := s.EmitirPase(ticket)
		return &EstadoSala{
			Estado: "admitido",
			Pase:   &pase,
		}
	}

	pos := turno - admitido
	return &EstadoSala{
		Estado:   "esperando",
		Posicion: &pos,
	}
}

func (s *SalaEsperaRedis) IniciarAdmitidor(stop <-chan struct{}) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	lote := max(int64(s.admitidosPorSeg/2), 1)
	keys := []string{redisKeyTickLock, redisKeyUltimoTurno, redisKeyAdmitidoHasta}

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), redisOpTimeout)
			_ = luaAvanzarSala.Run(ctx, s.rdb, keys, lote, 450).Err()
			cancel()
		}
	}
}

func (s *SalaEsperaRedis) Resumen() ResumenSala {
	ctx, cancel := context.WithTimeout(context.Background(), redisOpTimeout)
	defer cancel()

	vals, err := s.rdb.MGet(ctx, redisKeyUltimoTurno, redisKeyAdmitidoHasta).Result()
	if err != nil || len(vals) < 2 {
		return ResumenSala{AdmitidosPorSeg: s.admitidosPorSeg}
	}

	ultimo := parseRedisInt64(vals[0])
	admitido := parseRedisInt64(vals[1])

	return ResumenSala{
		EnCola:          max(ultimo-admitido, 0),
		TotalLlegadas:   ultimo,
		Admitidos:       admitido,
		AdmitidosPorSeg: s.admitidosPorSeg,
	}
}

func parseRedisInt64(v any) int64 {
	if s, ok := v.(string); ok {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
	}
	return 0
}

// LimitadorRedis implementa Limitador con ventana deslizante atómica compartida en Redis.
type LimitadorRedis struct {
	rdb       *redis.Client
	maximo    int
	ventanaMs int64
}

func NuevoLimitadorRedis(rdb *redis.Client, maximo, ventanaSeg int) *LimitadorRedis {
	return &LimitadorRedis{
		rdb:       rdb,
		maximo:    maximo,
		ventanaMs: int64(ventanaSeg) * 1000,
	}
}

func (l *LimitadorRedis) Permitir(ip string) (bool, int) {
	ctx, cancel := context.WithTimeout(context.Background(), redisOpTimeout)
	defer cancel()

	ahora := time.Now()
	ahoraMs := ahora.UnixMilli()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	miembro := fmt.Sprintf("%d-%s", ahora.UnixNano(), hex.EncodeToString(b))

	res, err := luaRateLimit.Run(ctx, l.rdb, []string{redisPrefixRateLimit + ip}, ahoraMs, l.ventanaMs, l.maximo, miembro).Int64Slice()
	if err != nil || len(res) < 2 {
		// Fail-open controlado para no tumbar el servicio ante un microcorte de Redis
		return true, 0
	}
	return res[0] == 1, int(res[1])
}
