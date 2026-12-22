# 관리 API 명세

로드 밸런서 관리 GUI 가 사용하는 REST API 와 SSE 이벤트입니다.

- 기본 주소: `http://<[REST] IP>:<[REST] PORT>` (`[REST] TLS=1` 이면 `https`)
- 요청/응답 본문: JSON (`Content-Type: application/json`)
- 시각 표기: `YYYY-MM-DD HH:mm:ss` (서버 로컬 시간)

## 1. 공통

### 1.1 응답 형식

모든 REST 응답은 아래 형식입니다.

```json
{ "result": 0, "data": {} }
```

| 필드 | 타입 | 설명 |
| --- | --- | --- |
| `result` | number | 결과 코드 (아래 표) |
| `data` | any | 성공 시 응답 내용. 실패 시 오류 메시지(문자열) 또는 `null` |

### 1.2 결과 코드

| result | 이름 | HTTP 상태 | 의미 |
| --- | --- | --- | --- |
| 0 | SUCCESS | 200 | 성공 |
| 1 | FAIL | 500 | 서버 처리 실패 (설정 적용 실패, 파일 읽기 실패 등) |
| 5 | INVALID_DATA | 400 | 요청 값이 잘못됨. `data` 에 사유 |
| 6 | INVALID_TOKEN | 406 | 로그인 세션이 없거나 만료됨. 다시 로그인해야 함 |
| 7 | INVALID_LOGIN | 406 | 아이디 또는 비밀번호가 틀림 |

> 인증 실패의 HTTP 상태는 401 이 아니라 406 입니다 (템플릿의 `httperr.UNAUTHORIZED` 값). 클라이언트는 `result` 로 판단합니다.

### 1.3 인증

- `POST /api/login` 을 제외한 모든 API 와 `/sse/connect`, `/log-config` 는 로그인이 필요합니다.
- 로그인에 성공하면 세션 쿠키가 설정되고, 이후 요청에 쿠키를 함께 보내면 됩니다.

| 쿠키 | 값 | 속성 |
| --- | --- | --- |
| `lb_session` | HS256 JWT (`sub`: 아이디, `exp`: 만료 시각) | `HttpOnly`, `SameSite=Strict`, `Path=/`, `TLS=1` 이면 `Secure` |

- 유효 시간: 12시간 (`internal/config/auth.go` 의 `SessionTTL`)
- 서명 키는 `internal/config/auth.go` 의 `ClusterKey` 로 만듭니다. 두 노드를 같은 값으로 빌드하면 한 노드에서 받은 세션으로 다른 노드도 호출할 수 있어, VIP 가 넘어가도 로그인이 유지됩니다. 프로세스를 다시 실행해도 세션은 만료 전까지 유효합니다.
- 쿠키 대신 `Authorization: Bearer <JWT>` 헤더도 받습니다. 노드 간 호출([10. 노드 간 API](#10-노드-간-api))이 이 방식으로 30초짜리 토큰을 보냅니다.

## 2. 인증

### POST /api/login

관리자 계정으로 로그인합니다. 인증 없이 호출할 수 있습니다.

요청

```json
{ "id": "admin", "password": "admin" }
```

| 필드 | 타입 | 필수 | 설명 |
| --- | --- | --- | --- |
| `id` | string | O | 아이디 |
| `password` | string | O | 비밀번호 (평문, 서버에서 sha256 으로 비교) |

응답

| HTTP | result | data |
| --- | --- | --- |
| 200 | 0 | `{"id": "admin"}`, `Set-Cookie: lb_session=...` |
| 400 | 5 | `"아이디와 비밀번호를 입력해 주세요."` |
| 406 | 7 | `"아이디 또는 비밀번호가 올바르지 않습니다."` |

### POST /api/logout

세션 쿠키를 지웁니다. 본문 없음.

응답: `200 {"result":0,"data":null}`

### GET /api/me

로그인 상태를 확인합니다.

응답: `200 {"result":0,"data":{"id":"admin"}}` / 세션이 없으면 `406 {"result":6,"data":null}`

## 3. 상태

### GET /api/status

HA 역할, 상대 노드, 풀/백엔드 헬스 상태를 돌려줍니다.

응답 `data`

```json
{
  "ha": {
    "enabled": true,
    "nodeId": "lb1",
    "role": "ACTIVE",
    "priority": 150,
    "preempt": false,
    "vip": "10.0.0.100/24",
    "since": "2026-12-08 13:49:38",
    "peer": {
      "address": "10.0.0.2:7946",
      "reachable": true,
      "nodeId": "lb2",
      "role": "STANDBY",
      "priority": 100,
      "lastSeen": "2026-12-08 13:52:10"
    }
  },
  "lb": {
    "active": true,
    "dataPlaneError": "",
    "pools": [
      {
        "name": "web",
        "backends": [
          {
            "address": "10.0.0.11:8080",
            "healthy": true,
            "activeConns": 3,
            "totalConns": 1520,
            "lastCheck": "2026-12-08 13:52:09",
            "lastError": ""
          }
        ]
      }
    ]
  },
  "cluster": {
    "enabled": true,
    "peerApi": "http://10.0.0.2:8080",
    "reachable": true,
    "configInSync": true,
    "lastError": "",
    "checkedAt": "2026-12-08 13:52:08"
  }
}
```

| 필드 | 설명 |
| --- | --- |
| `ha.enabled` | `[HA] ENABLE`. false 면 단일 노드이며 `peer` 는 빈 값 |
| `ha.role` | `ACTIVE` / `STANDBY` |
| `ha.since` | 현재 역할이 된 시각 |
| `ha.peer.reachable` | 상대 하트비트를 `TIMEOUT_MS` 안에 받고 있는지 |
| `ha.peer.role` | 상대가 보낸 역할. 한 번도 받지 못했으면 `""` |
| `ha.peer.lastSeen` | 마지막 하트비트 수신 시각. 없으면 `""` |
| `lb.active` | 이 노드의 리스너(데이터 플레인)가 동작 중인지 |
| `lb.dataPlaneError` | 리스너 시작 실패 사유. 정상이면 `""` |
| `lb.pools[].backends[].activeConns` | 현재 중계 중인 연결(L7 은 처리 중인 요청) 수 |
| `lb.pools[].backends[].totalConns` | 기동 이후 누적 연결/요청 수 (설정 변경 시 초기화) |
| `lb.pools[].backends[].lastCheck` | 마지막 헬스체크 시각. 아직 없으면 `""` |
| `cluster.enabled` | `[HA] ENABLE=1` 이고 `[HA] PEER_API` 가 있으면 true. false 면 설정 동기화를 하지 않음 |
| `cluster.reachable` | 마지막 확인(5초마다)에서 상대 관리 API 가 응답했는지 |
| `cluster.configInSync` | 두 노드의 lb.json 이 같은지 (기본값을 채운 설정끼리 비교) |
| `cluster.lastError` | 상대 관리 API 호출 실패 사유 |

## 4. LB 설정 (lb.json)

### GET /api/config

현재 적용된 lb.json 을 돌려줍니다. 비워 둔 값은 기본값이 채워진 상태입니다.

응답 `data`: [LBSpec](#lbspec)

### PUT /api/config

lb.json 전체를 교체합니다. 검증 → 적용 → 파일 저장 순서로 처리하며 **즉시 적용**됩니다.

`cluster.enabled` 구성에서는 두 노드에 함께 저장합니다.

1. 이 노드에서 검사하고, 상대 노드에서 검사합니다 (`POST /api/node/config/validate`).
2. 상대가 값 오류로 거부하면 아무 노드에도 적용하지 않고 `400` 을 돌려줍니다 (메시지 앞에 `상대 노드(<NODE_ID>): `).
3. 이 노드에 적용합니다.
4. 1단계에서 상대가 응답했으면 상대에도 적용합니다 (`PUT /api/node/config`). 상대가 응답하지 않았거나 적용에 실패하면 이 노드만 적용된 채로 `data.peer.error` 에 사유를 담습니다.

- Active 노드면 리스너를 모두 내렸다가(기존 연결은 `DRAIN_TIMEOUT_MS` 까지 대기) 새 설정으로 다시 엽니다.
- 새 리스너를 열지 못하면(포트 사용 중 등) 이전 설정으로 되돌리고 실패를 돌려줍니다.
- 같은 주소의 백엔드는 헬스 상태를 이어받습니다.

요청: [LBSpec](#lbspec)

응답

| HTTP | result | data |
| --- | --- | --- |
| 200 | 0 | `{"spec": <적용된 LBSpec>, "peer": {"enabled", "synced", "error"}}` |
| 400 | 5 | 검증 오류 메시지 (예: `pool "web": duplicated name`, `상대 노드(lb2): pool "web": tls: load ca: ...`) |
| 500 | 1 | 적용/저장 실패 메시지 (예: `apply listeners: listener "http": listen tcp :80: bind: address already in use`) |

| `peer` 필드 | 설명 |
| --- | --- |
| `enabled` | `cluster.enabled` 와 같음. false 면 이 노드에만 저장 |
| `synced` | 상대 노드에도 적용됨 |
| `error` | 상대 노드에 적용하지 못한 이유. 성공이면 `""` |

### POST /api/config/push

이 노드의 현재 lb.json 을 상대 노드에 보내 적용합니다. 두 노드 설정이 다를 때(`cluster.configInSync=false`) 사용합니다. 본문 없음.

| HTTP | result | data |
| --- | --- | --- |
| 200 | 0 | `null` |
| 400 | 5 | 동기화 구성이 아님, 또는 상대가 값 오류로 거부 |
| 500 | 1 | 상대 연결/적용 실패 |

### LBSpec

```json
{
  "pools": [
    {
      "name": "web",
      "healthCheck": { "type": "http", "path": "/health", "intervalMs": 2000, "timeoutMs": 1000, "fall": 3, "rise": 2 },
      "backends": [ { "address": "10.0.0.11:8080" }, { "address": "10.0.0.12:8080" } ]
    },
    {
      "name": "api",
      "healthCheck": { "type": "http", "path": "/health" },
      "backends": [ { "address": "10.0.0.21:8443" } ],
      "tls": { "caFile": "cert/backend-ca.crt", "serverName": "api.internal" }
    }
  ],
  "listeners": [
    {
      "name": "https",
      "mode": "l7",
      "address": ":443",
      "pool": "",
      "tls": { "certFile": "cert/server.crt", "keyFile": "cert/server.key" },
      "routes": [
        { "host": "", "pathPrefix": "/", "pool": "web" },
        { "host": "api.example.com", "pathPrefix": "/v1/", "pool": "api" }
      ]
    },
    { "name": "db", "mode": "l4", "address": ":15432", "pool": "db" }
  ]
}
```

PoolSpec

| 필드 | 타입 | 필수 | 기본값 | 설명 |
| --- | --- | --- | --- | --- |
| `name` | string | O | | 풀 이름. 중복 불가 |
| `backends[].address` | string | O | | `host:port`. 풀 안에서 중복 불가, 1개 이상 |
| `healthCheck.type` | string | | `tcp` | `tcp`(연결 성공) / `http`(GET, 2xx·3xx 정상) |
| `healthCheck.path` | string | | `/` | http 검사 경로 |
| `healthCheck.intervalMs` | number | | 2000 | 검사 주기 |
| `healthCheck.timeoutMs` | number | | 1000 | 검사 1회 타임아웃 |
| `healthCheck.fall` | number | | 3 | 연속 실패 시 down |
| `healthCheck.rise` | number | | 2 | 연속 성공 시 up |
| `tls` | object | | 없음 | 지정하면 백엔드로 HTTPS 요청. 아래 BackendTLSSpec |

숫자 값을 0 이하로 보내거나 생략하면 기본값이 됩니다. 기동 직후 첫 검사 결과는 rise/fall 없이 바로 반영합니다.

BackendTLSSpec (풀의 `tls`)

| 필드 | 타입 | 필수 | 설명 |
| --- | --- | --- | --- |
| `caFile` | string | | 백엔드 인증서를 발급한 CA 인증서(PEM) 경로, 서버 실행 폴더 기준. 비우면 시스템 CA 로 검증 |
| `serverName` | string | | 인증서에서 확인할 이름(SNI 로도 전송). 비우면 백엔드 주소의 host(IP) |
| `insecureSkipVerify` | boolean | | `true` 면 인증서를 검증하지 않음. `caFile` 과 함께 쓸 수 없음 |

- 적용 대상: L7 리스너의 중계 요청과 `http` 헬스체크. `tcp` 헬스체크와 L4 중계는 TCP 그대로이므로 영향이 없습니다.
- 리스너의 `tls`(클라이언트 → LB)와는 독립입니다. 둘 다 지정하면 HTTPS 로 받아 HTTPS 로 다시 보냅니다.
- TLS 1.2 이상, 백엔드와는 HTTP/1.1 로 통신합니다.
- 인증서 검증 실패는 헬스체크 오류(`lastError`)에 `x509: ...` 로 표시되고 해당 백엔드는 down 이 됩니다.

ListenerSpec

| 필드 | 타입 | 필수 | 설명 |
| --- | --- | --- | --- |
| `name` | string | O | 리스너 이름. 중복 불가 |
| `mode` | string | O | `l4` / `l7` |
| `address` | string | O | 수신 주소 `ip:port`. 호스트를 비우면(`:80`) 모든 주소에서 수신. 중복 불가 |
| `pool` | string | l4 | l4 전용. 연결을 보낼 풀. l7 은 `""` |
| `tls` | object | | l7 전용. 지정하면 클라이언트 HTTPS 를 받아 복호화(TLS 종료) (`certFile`, `keyFile` 경로, 서버 실행 폴더 기준). 백엔드로의 HTTPS 는 풀의 `tls` |
| `routes` | array | l7 | l7 전용. 1개 이상 |

RouteSpec

| 필드 | 타입 | 필수 | 설명 |
| --- | --- | --- | --- |
| `host` | string | | 일치할 Host (포트 제외, 소문자). 비우면 모든 호스트 |
| `pathPrefix` | string | | `/` 로 시작. 비우면 `/` |
| `pool` | string | O | 보낼 풀 |

규칙 우선순위: `host` 가 지정된 규칙 → 그 안에서 `pathPrefix` 가 가장 긴 규칙. 일치하는 규칙이 없으면 `404`, 풀에 정상 백엔드가 없으면 `503`, 백엔드 연결/응답 실패는 `502` 를 클라이언트에 돌려줍니다.

## 5. 트래픽

### GET /api/traffic

최근 요청(L4 는 연결)과 최근 오류를 최신 것부터 돌려줍니다. 이후 변화는 SSE `traffic` 이벤트로 받습니다. 기록은 메모리에만 있어 재시작하면 지워집니다.

응답 `data`

```json
{ "requests": [ /* TrafficRequest, 최대 500건 */ ], "errors": [ /* TrafficRequest, 최대 200건 */ ] }
```

- `errors` 는 실패한 요청(`error` 가 있거나 `status >= 500`)만 따로 보관합니다. 성공 요청이 많아도 밀려나지 않습니다.
- 같은 요청이 `requests` 와 `errors` 에 함께 있을 수 있습니다 (`id` 가 같음).

TrafficRequest

| 필드 | 타입 | 설명 |
| --- | --- | --- |
| `id` | number | 이 노드 프로세스 안에서 1씩 증가하는 번호. 재시작하면 1부터 다시 시작 |
| `time` | string | 요청(연결) 시작 시각 |
| `listener` | string | 리스너 이름 |
| `route` | string | 일치한 규칙 `host + pathPrefix` (예: `/api/`, `api.example.com/v1/`). L4 와 규칙 없음은 `""` |
| `pool` | string | 풀 이름. 규칙이 없으면 `""` |
| `backend` | string | 보낸 백엔드 `host:port`. 정상 백엔드가 없으면 `""` |
| `client` | string | 클라이언트 IP |
| `method` | string | HTTP 메서드. L4 는 `""` |
| `host` | string | 요청 Host 헤더. L4 는 `""` |
| `path` | string | 요청 경로 (쿼리 문자열 제외). L4 는 `""` |
| `status` | number | 클라이언트에 보낸 HTTP 상태. L4 와 응답 전 끊긴 요청은 0 |
| `error` | string | 실패 사유 (`no route`, `no healthy backend`, 백엔드 연결 오류 등). 성공은 `""` |
| `latencyMs` | number | L7: 응답 완료까지, L4: 백엔드 연결까지 걸린 시간(ms) |

## 6. 환경 설정 (env.ini)

### GET /api/env

현재 env.ini 파일 내용(섹션/키/주석)을 돌려줍니다.

응답 `data`

```json
{
  "sections": [
    {
      "name": "LB",
      "keys": [
        { "key": "DIAL_TIMEOUT_MS", "value": "3000", "comment": "백엔드 연결 타임아웃", "scope": "common" }
      ]
    }
  ],
  "restartRequired": false,
  "startedAt": "2026-12-22T17:31:01.832582+09:00"
}
```

| 필드 | 설명 |
| --- | --- |
| `sections[].keys[].comment` | 키 바로 위에 적힌 주석 (`;` 제거) |
| `sections[].keys[].scope` | `common`(두 노드 값이 같아야 함) / `node`(노드마다 다름) / `fixed`(접속에 영향을 주어 API 로 바꿀 수 없음). 목록에 없는 키는 `node` |
| `restartRequired` | 기동 이후 env.ini 파일이 바뀌어 재시작해야 적용되는 값이 있는지 |
| `startedAt` | 이 노드 서비스가 시작된 시각. 재시작하면 바뀌므로 재시작 완료 확인에 씁니다 |

`scope` 구분

| scope | 키 |
| --- | --- |
| `common` | `[REST] CORS`, `[DEPLOY_STAGE] MODE`, `[LOG] LEVEL/DUMP`, `[LB] DIAL_TIMEOUT_MS/DRAIN_TIMEOUT_MS`, `[HA] INTERVAL_MS/TIMEOUT_MS/PREEMPT/SCRIPT_DIR/SCRIPT_SHELL` |
| `node` | `[HA] PRIORITY/BIND/PEER` |
| `fixed` | `[REST] IP/PORT/TLS/SSLCERT/SSLKEY/CACERT`, `[LB] CONFIG_FILE`, `[HA] ENABLE/NODE_ID/VIP/INTERFACE/PEER_API` |

### PUT /api/env

env.ini 의 값을 바꿔 저장합니다. **재시작 후 적용**됩니다.

- 파일에 있는 섹션/키의 값만 바꿉니다. 섹션/키 추가·삭제는 할 수 없습니다.
- 보낸 키만 바뀌고 나머지는 그대로 둡니다.
- 재시작 후 기동에 실패하지 않도록 검사를 통과해야 저장합니다.
- `scope: fixed` 키는 현재 값과 다르게 보내면 거부합니다. (같은 값은 그대로 보내도 됩니다)
- 이 노드에만 저장합니다. 두 노드를 함께 저장하려면 `PUT /api/cluster/env` 를 씁니다.

요청

```json
{
  "sections": [
    { "name": "LB", "keys": [ { "key": "DIAL_TIMEOUT_MS", "value": "1500" } ] }
  ]
}
```

검사 항목

| 키 | 조건 |
| --- | --- |
| `[REST] PORT` | 필수, 1~65535 |
| `[REST] TLS`, `[DEPLOY_STAGE] MODE` | 0 또는 1 |
| `[LOG] LEVEL` | DEBUG, INFO, WARN, ERROR |
| `[LOG] DUMP`, `[HA] ENABLE`, `[HA] PREEMPT` | 0/1, true/false |
| `[LB] DIAL_TIMEOUT_MS`, `[HA] INTERVAL_MS`, `[HA] TIMEOUT_MS` | 1 이상 숫자 |
| `[LB] DRAIN_TIMEOUT_MS` | 0 이상 숫자 |
| `[HA] PRIORITY` | 1~255 |
| HA 사용 시 (`ENABLE=1`) | `PEER` 필수·주소 형식, `NODE_ID` 1~64자, `TIMEOUT_MS > INTERVAL_MS`, `VIP` 는 CIDR, `INTERFACE` 형식, `PEER_API` 는 `http(s)://IP:포트` |
| `scope: fixed` 키 | 현재 값과 같아야 함 (`접속에 영향을 주는 키라 화면에서 바꿀 수 없습니다…`) |
| 모든 값 | 줄바꿈 불가 |

빈 값으로 보낸 숫자 키는 기본값을 사용합니다.

응답

| HTTP | result | data |
| --- | --- | --- |
| 200 | 0 | 저장 후의 env (GET /api/env 와 같은 형식, `restartRequired: true`) |
| 400 | 5 | 검사 오류 메시지 (예: `[HA] TIMEOUT_MS: INTERVAL_MS 보다 커야 합니다`, `알 수 없는 키입니다: [LB] NOPE`) |

### POST /api/restart

응답을 보낸 뒤 서비스를 정리하고 env.ini 를 다시 읽어 다시 시작합니다. 본문 없음.

- 프로세스는 유지되므로 로그인 세션도 유지됩니다.
- 재시작하는 동안(보통 1초 이내, 처리 중인 연결이 있으면 최대 `DRAIN_TIMEOUT_MS`) 이 노드는 트래픽을 처리하지 않습니다. HA 사용 중이면 상대 노드가 Active 를 이어받습니다.
- `[REST] IP/PORT` 를 바꿨다면 새 주소로 접속해야 합니다.
- `[DEPLOY_STAGE] MODE` 변경은 프로세스를 다시 실행해야 적용됩니다.
- 재시작 완료 여부는 `GET /api/env` 의 `startedAt` 이 바뀌었는지로 확인합니다.

응답: `200 {"result":0,"data":null}`

### PUT /api/cluster/env

이 노드와 상대 노드의 env.ini 를 함께 저장합니다. 관리 화면의 **저장**이 사용합니다.

1. 양쪽 검사: 이 노드는 직접, 상대 노드는 `POST /api/node/env/validate` 로 검사합니다. 어느 한쪽이라도 실패하거나 상대가 응답하지 않으면 **아무 데도 저장하지 않습니다**.
2. 이 노드 저장 → 상대 노드 저장. 상대 저장만 실패하면 `peerError` 에 이유를 담습니다.

요청 (`null` 인 쪽은 저장하지 않음. 상대 노드 쪽을 보내려면 `cluster.enabled` 여야 함)

```json
{
  "self": [ { "name": "LOG", "keys": [ { "key": "LEVEL", "value": "DEBUG" } ] } ],
  "peer": [ { "name": "LOG", "keys": [ { "key": "LEVEL", "value": "DEBUG" } ] } ]
}
```

응답

| HTTP | result | data |
| --- | --- | --- |
| 200 | 0 | `{"self": <env>, "peer": <env>, "peerError": "..."}`. 저장하지 않은 쪽은 없음 |
| 400 | 5 | 검사 오류. `이 노드: …` 또는 `상대 노드(lb2): …` 로 시작 |
| 500 | 1 | 상대 노드 연결 실패 (아무 데도 저장하지 않음) |

### GET /api/peer/env, POST /api/peer/restart

상대 노드의 `GET /api/env`, `POST /api/restart` 를 이 노드가 대신 호출합니다. 요청/응답은 이 노드용 API 와 같습니다. 브라우저는 VIP(이 노드)로만 접속하고 상대 노드에 직접 접속하지 않아도 됩니다.

- `cluster.enabled` 가 아니면 `400` (result 5), 연결 실패는 `500` (result 1)

관리 화면의 **두 노드 순차 재시작**은 이 API 들로 Standby → Active 순서로 재시작합니다. 앞 노드의 `startedAt` 이 바뀌고 `GET /api/status` 의 `ha.peer.reachable` 이 `true` 가 된 뒤에 뒤 노드를 재시작합니다.

## 7. 로그 설정

### GET /log-config

로그 레벨/덤프 여부를 조회하고, 쿼리를 주면 바꿉니다. 실행 중에만 유지되며 재시작하면 env.ini 값으로 돌아갑니다.

| 쿼리 | 값 | 설명 |
| --- | --- | --- |
| `level` | debug, info, warn, error | 로그 레벨 (대소문자 무시) |
| `dump` | true, false | 요청/응답 덤프 |

응답: `200 {"result":0,"data":{"level":"INFO","dump":false}}` / 잘못된 값이면 `400 {"result":5,"data":null}` (아무것도 바뀌지 않음)

## 8. 실시간 이벤트 (SSE)

### GET /sse/connect

`text/event-stream` 으로 이벤트를 계속 보냅니다. 로그인 쿠키가 필요하며, 세션이 없으면 `406` 으로 응답하고 연결을 닫습니다.

```
event: traffic
data: {"time":"2026-12-08 13:50:05","flows":[...],"conns":[...],"requests":[...],"errors":[...]}
```

`data` 는 한 줄 JSON 입니다. 연결 직후 오는 `connect` 이벤트는 연결 확인용이며 `data` 가 JSON 이 아니므로 무시합니다.

| 이벤트 | 시점 | data |
| --- | --- | --- |
| `connect` | 연결 직후 1회 | 연결 확인 (JSON 아님) |
| `traffic` | 1초마다 | TrafficState |
| `ha` | 이 노드의 역할이 바뀔 때 | HAState |
| `backend` | 백엔드 헬스 상태가 바뀔 때 (기동 후 첫 검사 포함) | BackendState |

TrafficState

| 필드 | 설명 |
| --- | --- |
| `time` | 집계 시각 |
| `flows[]` | 지난 1초 동안 경로별 요청(L4 는 새 연결) 수. 요청이 없던 경로는 빠짐 |
| `flows[].listener`, `route`, `pool`, `backend` | 경로 (TrafficRequest 와 같은 의미, 실패한 단계 이후는 `""`) |
| `flows[].count` | 요청 수 |
| `flows[].errors` | 그중 실패 또는 5xx 응답 수 |
| `conns[]` | 백엔드별 현재 연결 수 `{pool, address, active}` |
| `requests[]` | 지난 1초 동안의 요청, 최신 것부터 최대 20건 (TrafficRequest) |
| `errors[]` | 지난 1초 동안의 오류 요청, 최신 것부터 최대 50건 (TrafficRequest). `requests` 와 겹칠 수 있음 |

HAState

```json
{ "nodeId": "lb1", "role": "ACTIVE", "reason": "peer heartbeat timeout", "time": "2026-12-08 13:52:10" }
```

`reason` 값: `peer heartbeat timeout`, `both active, peer has higher priority`, `preempt`, `peer is standby and has lower priority`, `ha disabled (single node)`, `shutdown`

BackendState

```json
{ "pool": "web", "address": "10.0.0.11:8080", "healthy": false, "error": "dial tcp 10.0.0.11:8080: connect: connection refused", "time": "2026-12-08 13:52:10" }
```

## 9. 예시 (curl)

```sh
# 로그인 (쿠키를 jar 파일에 저장)
curl -c jar -X POST -H 'Content-Type: application/json' \
  -d '{"id":"admin","password":"admin"}' http://127.0.0.1:8080/api/login

# 상태 조회
curl -b jar http://127.0.0.1:8080/api/status

# 백엔드 추가 (설정 전체를 받아 수정한 뒤 PUT)
curl -b jar http://127.0.0.1:8080/api/config | jq '.data | .pools[0].backends += [{"address":"10.0.0.13:8080"}]' > new.json
curl -b jar -X PUT -H 'Content-Type: application/json' -d @new.json http://127.0.0.1:8080/api/config

# env.ini 값 변경 후 재시작
curl -b jar -X PUT -H 'Content-Type: application/json' \
  -d '{"sections":[{"name":"LOG","keys":[{"key":"LEVEL","value":"DEBUG"}]}]}' http://127.0.0.1:8080/api/env
curl -b jar -X POST http://127.0.0.1:8080/api/restart

# 실시간 이벤트
curl -N -b jar http://127.0.0.1:8080/sse/connect
```

## 10. 노드 간 API

`cluster.enabled` 구성에서 한 노드가 상대 노드를 호출할 때 씁니다. 이 노드에만 적용하고 다시 상대를 부르지 않습니다. 인증은 `Authorization: Bearer <JWT>` (`ClusterKey` 로 서명, 30초 유효).

| 메서드 | 경로 | 설명 |
| --- | --- | --- |
| GET | `/api/node/info` | `{"nodeId", "role", "configHash"}`. 상대 노드가 5초마다 설정 비교에 사용 |
| POST | `/api/node/config/validate` | LBSpec 검사만 (인증서·CA 파일 확인 포함). 오류면 `400` result 5 |
| PUT | `/api/node/config` | LBSpec 을 이 노드에만 적용 |
| POST | `/api/node/env/validate` | env.ini 저장 요청(`{"sections": [...]}`)을 검사만. 오류면 `400` result 5 |

기동 시 동기화: 노드가 켜질 때 HA 를 시작하기 전에 상대의 `GET /api/node/info` 를 호출합니다(최대 3초). 상대가 `ACTIVE` 이고 `configHash` 가 다르면 상대의 `GET /api/config` 를 받아 적용합니다.
