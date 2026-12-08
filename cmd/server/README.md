# L4/L7 로드 밸런서

Go(Gin)로 만든 L4/L7 로드 밸런서입니다. 두 대의 LB 노드를 active-standby 로 이중화하고, 관리 GUI 에서 설정 변경과 트래픽 흐름 확인을 할 수 있습니다. 인터넷이 차단된 폐쇄망에서 외부 리소스 없이 동작합니다.

## 소개

### 주요 기능

| 구분 | 내용 |
| --- | --- |
| L4 (TCP) | TCP 연결을 그대로 백엔드로 중계 (half-close 지원) |
| L7 (HTTP) | Host / 경로 접두사 규칙으로 풀 선택, `X-Forwarded-*` 헤더 추가, 원래 Host 유지 |
| TLS 종료 | L7 리스너에서 인증서 파일로 HTTPS 를 복호화하고 백엔드로는 HTTP 로 전달 (TLS 1.2 이상) |
| 분산 | 정상 백엔드 사이 라운드로빈 |
| 헬스체크 | TCP 연결 또는 HTTP GET(2xx/3xx 정상), rise/fall 기준으로 up/down 판정 |
| 이중화(HA) | UDP 하트비트로 상대 노드 감시, Active 노드가 VIP 를 가지고 트래픽 처리, 장애 시 Standby 가 이어받음 |
| 관리 GUI | 로그인, 트래픽 경로 시각화, lb.json / env.ini 편집, 재시작 |

### 동작 구조

```
클라이언트 → VIP:포트 (리스너) → 규칙 (L7: Host/경로) → 풀 → 백엔드
```

리스너는 Active 노드만 엽니다.

- **LB**: 리스너(수신 주소)로 들어온 요청을 규칙에 따라 풀로 보내고, 풀 안의 정상 백엔드 중 하나로 중계합니다.
- **HA**: 두 노드가 하트비트를 주고받습니다. Active 노드만 VIP 를 가지고 리스너를 엽니다. Active 가 응답하지 않으면 Standby 가 VIP 를 가져와 Active 가 됩니다.
- 헬스체크는 Standby 에서도 계속 돌기 때문에, Active 로 바뀌는 즉시 정확한 상태로 분산합니다.

### 설정 파일

| 파일 | 내용 | 변경 방법 | 적용 시점 |
| --- | --- | --- | --- |
| `env.ini` | 관리 API 주소, 로그, 타임아웃, HA 설정 | GUI 환경 설정, 직접 편집 | 재시작 후 |
| `lb.json` | 풀, 백엔드, 헬스체크, 리스너, 규칙 | GUI LB 설정, `PUT /api/config` | 저장 즉시 |

## 빌드

GUI 빌드 결과물(`build/`)은 저장소에 포함되어 있습니다. 서버에서는 Go 빌드만 하면 되고 Node.js 는 필요 없습니다.

```sh
go build -o cmd/server/server ./cmd/server
```

### GUI 를 수정한 경우

`web/` 의 소스를 바꿨다면 Node.js 가 있는 PC 에서 다시 빌드하고 `cmd/server/build/` 를 함께 커밋합니다.

- Node.js **20.19 이상** (22 LTS 권장)이 필요합니다. Ubuntu 20.04 기본 패키지(`apt install nodejs`)는 v10 이라 빌드되지 않습니다.
- `node_modules` 는 OS 마다 다르므로(TypeScript 7 이 OS 별 실행 파일을 설치) 다른 PC 에서 복사하지 말고 빌드할 PC 에서 `npm install` 합니다.

```sh
cd web
npm install
npm run build        # 타입 검사 후 cmd/server/build/ 에 생성
cd ..
git add cmd/server/build web
git commit
```

### 배포 파일

배포할 때는 이 폴더(`cmd/server/`)에서 아래 파일을 함께 옮깁니다.

```
server          실행 파일
build/          GUI (빌드 결과물)
env.ini         example.env.ini 를 복사해 값을 채운 파일
lb.json         example.lb.json 을 복사해 값을 채운 파일 (없으면 빈 설정으로 시작)
```

## 실행

서버는 반드시 이 폴더에서 실행합니다. `env.ini`, `lb.json`, `build/`, `log/` 를 현재 폴더 기준으로 찾습니다.

```sh
cd cmd/server
cp example.env.ini env.ini     # 처음 한 번, 값 수정
cp example.lb.json lb.json     # 처음 한 번, 값 수정
./server
```

- 종료: `Ctrl+C` 또는 `SIGTERM`. 처리 중인 연결을 `DRAIN_TIMEOUT_MS` 동안 기다린 뒤 종료합니다.
- 로그: `log/` 폴더 (일별 파일)와 콘솔
- `[DEPLOY_STAGE] MODE=1` 이면 비정상 종료 시 3초 뒤 자동으로 다시 시작합니다.

### 관리자 계정

계정은 `internal/config/auth.go` 에 고정되어 있습니다. 기본값은 `admin` / `admin` 이므로 **운영 전에 반드시 바꾼 뒤 다시 빌드**합니다.

```sh
echo -n '새비밀번호' | sha256sum     # macOS: shasum -a 256
```

출력된 해시를 `AdminPasswordSHA256` 에 넣습니다. `-n` 을 빼면 줄바꿈까지 해시되어 로그인이 되지 않습니다.

### HA 구성 (active-standby)

두 노드의 `env.ini` 를 아래처럼 맞춥니다.

| 키 | 노드 A | 노드 B | 설명 |
| --- | --- | --- | --- |
| `ENABLE` | 1 | 1 | |
| `NODE_ID` | lb1 | lb2 | 서로 달라야 함 |
| `PRIORITY` | 150 | 100 | 높은 쪽이 Active |
| `BIND` | 0.0.0.0:7946 | 0.0.0.0:7946 | 하트비트 수신 |
| `PEER` | 10.0.0.2:7946 | 10.0.0.1:7946 | 상대 노드 |
| `VIP` | 10.0.0.100/24 | 10.0.0.100/24 | CIDR 형식 |
| `INTERFACE` | eth0 | eth0 | VIP 를 붙일 NIC |

- VIP 를 쓰려면 root 권한과 `ip` 명령이 필요합니다. `arping` 이 있으면 전환 시 GARP 를 보냅니다.
- `PREEMPT=1` 이면 우선순위가 높은 노드가 복구될 때 Active 를 되찾습니다. 기본값(0)은 전환 횟수를 줄이기 위해 되찾지 않습니다.
- `lb.json` 은 노드 간에 동기화되지 않습니다. 한쪽에서 바꾸면 상대 노드에도 같은 설정을 적용해야 합니다.

## GUI 사용법

브라우저에서 `http://<REST IP>:<REST PORT>/` 로 접속해 로그인합니다. (기본 `http://127.0.0.1:8080/`)
화면 오른쪽 위의 **도움말**을 누르면 이 문서를 볼 수 있습니다.

### 트래픽

- **노드 상태**: 이 노드와 상대 노드의 역할(ACTIVE/STANDBY), 마지막 하트비트, VIP 를 보여줍니다.
- **트래픽 흐름도**: `VIP:포트 → 규칙 → 풀 → 백엔드` 경로를 그립니다.
  - 선 굵기와 `n/s` 는 지난 1초 동안의 요청 수입니다. L4 는 새 연결 수입니다.
  - 백엔드의 초록 점은 정상, 빨간 점은 down 입니다. down 이면 마지막 오류가 함께 표시됩니다.
  - `규칙 없음`, `정상 백엔드 없음` 은 중계하지 못한 요청 수입니다.
  - 흐리게 표시된 풀은 어떤 리스너에서도 쓰지 않는 풀입니다.
- **최근 요청**: 최근 100건의 요청(L4 는 연결)과 결과, 지연 시간입니다.
  - 행에 마우스를 올리거나 Tab 으로 이동하면 그 요청이 지나간 경로가 흐름도에 진하게 표시됩니다.
  - 표 안에 있는 동안은 목록 갱신을 멈춥니다.
- Standby 노드에서는 트래픽이 없습니다. Active 노드의 GUI 에서 확인합니다.

### LB 설정 (lb.json)

- 풀: 이름, 헬스체크(TCP 연결 / HTTP GET, 주기, 타임아웃, fall, rise), 백엔드 주소(`host:port`)
  - 숫자 칸을 비우면 기본값(주기 2000ms, 타임아웃 1000ms, fall 3, rise 2)을 씁니다.
  - 풀 이름을 바꾸면 그 풀을 쓰는 리스너와 규칙도 함께 바뀝니다.
- 리스너: 이름, 모드(L7/L4), 수신 주소(예: `:80`), L4 는 풀, L7 은 규칙과 TLS
  - 규칙은 Host 가 지정된 규칙이 먼저, 그다음 경로 접두사가 긴 규칙이 우선합니다.
- **저장**을 누르면 확인 후 바로 적용합니다. Active 노드에서는 리스너가 다시 시작되며, 처리 중인 연결은 `DRAIN_TIMEOUT_MS` 동안 기다립니다.
- 적용에 실패하면(포트 충돌, 인증서 오류 등) 이전 설정으로 되돌리고 오류를 표시합니다.

### 환경 설정 (env.ini)

- 키마다 값을 고치고 **저장**합니다. 키 옆의 설명은 `env.ini` 주석입니다.
- 저장 전에 형식을 검사합니다 (포트 범위, 숫자, HA 사용 시 PEER/NODE_ID/TIMEOUT/VIP 등). 재시작 후 기동에 실패할 값은 저장되지 않습니다.
- 저장한 값은 **재시작**을 눌러야 적용됩니다. 재시작은 프로세스 안에서 서비스만 다시 띄우므로 로그인이 유지됩니다.
  - 재시작하는 동안 이 노드의 트래픽 처리가 잠시 멈춥니다. HA 사용 중이면 상대 노드가 Active 를 이어받습니다.
  - `REST IP/PORT` 를 바꿨다면 재시작 후 새 주소로 접속합니다.
  - `[DEPLOY_STAGE] MODE` 변경은 프로세스를 직접 다시 실행해야 적용됩니다.

## 관리 API

요청/응답 필드, 오류 코드, SSE 이벤트 형식은 같은 폴더의 [API.md](API.md) 에 있습니다. 아래는 요약입니다.

모든 응답은 `{"result": <코드>, "data": <내용>}` 형식입니다. `result` 0 은 성공, 5 는 잘못된 값, 6 은 로그인 필요, 7 은 로그인 실패입니다.
`/api/login` 외에는 로그인 쿠키(`lb_session`)가 필요합니다.

| 메서드 | 경로 | 설명 |
| --- | --- | --- |
| POST | `/api/login` | 로그인 `{"id","password"}` |
| POST | `/api/logout` | 로그아웃 |
| GET | `/api/me` | 로그인 상태 확인 |
| GET | `/api/status` | HA 역할, 상대 노드, 풀/백엔드 헬스 상태 |
| GET / PUT | `/api/config` | lb.json 조회 / 전체 교체 (즉시 적용) |
| GET | `/api/traffic` | 최근 요청 100건 |
| GET / PUT | `/api/env` | env.ini 조회 / 저장 (재시작 후 적용) |
| POST | `/api/restart` | env.ini 를 다시 읽어 재시작 |
| GET | `/sse/connect` | 실시간 이벤트: `traffic`(1초 집계), `ha`(역할 변경), `backend`(헬스 변경) |
| GET | `/log-config` | 로그 레벨/덤프 조회 및 변경 (`?level=debug&dump=false`) |

curl 예시:

```sh
curl -c jar -X POST -d '{"id":"admin","password":"admin"}' http://127.0.0.1:8080/api/login
curl -b jar http://127.0.0.1:8080/api/status
```

## GUI 개발

Node.js 20.19 이상이 필요합니다.

```sh
cd web
npm install
LB_API=http://127.0.0.1:8080 npm run dev   # http://localhost:3000, /api 와 /sse 는 LB_API 로 전달
npm run typecheck
```

## 참고

- 관리 API 는 관리망 IP 에만 bind 합니다 (`[REST] IP`). 비밀번호가 평문으로 전송되므로 관리망 밖에서 접근한다면 `TLS=1` 로 HTTPS 를 사용합니다.
- GUI 를 새로 배포한 뒤 화면이 바뀌지 않으면 브라우저에서 강력 새로고침(Ctrl+Shift+R)을 합니다.
- 인증서, 키 파일과 실제 값이 들어간 `env.ini`, `lb.json` 은 저장소에 커밋하지 않습니다.
