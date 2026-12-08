# 관리 GUI (프론트엔드)

로드 밸런서 관리 화면의 소스입니다. React + TypeScript 로 만들고 Vite 로 빌드합니다.
빌드 결과물은 `cmd/server/build/` 에 생성되고, Go 서버가 정적 파일(SPA)로 서빙합니다.

빌드 결과물은 저장소에 커밋되어 있으므로 **서버 배포에는 Node.js 가 필요 없습니다.** GUI 를 수정할 때만 이 문서의 절차를 따릅니다.

## 요구 사항

- Node.js **20.19 이상** (22 LTS 권장). Vite 8 이 요구하는 버전입니다.
  - Ubuntu 20.04 기본 패키지(`apt install nodejs`)는 v10 이라 `npm run build` 에서 문법 오류가 납니다.
  - 폐쇄망이면 nodejs.org 의 `node-v22.x-linux-x64.tar.xz` 를 받아 옮긴 뒤 압축을 풀고 `bin/` 을 PATH 에 추가합니다.
- `node_modules` 는 OS 마다 다릅니다 (TypeScript 7 이 OS 별 실행 파일을 설치). 다른 PC 에서 복사하지 말고 빌드할 PC 에서 `npm install` 합니다.

## 명령

```sh
cd web
npm install          # 처음 한 번
npm run dev          # 개발 서버 http://localhost:3000
npm run typecheck    # 타입 검사 (tsc --noEmit)
npm run build        # 타입 검사 후 ../cmd/server/build/ 에 빌드
```

### 개발 서버

`npm run dev` 는 `/api`, `/sse` 요청을 Go 서버로 넘깁니다. 기본 주소는 `http://127.0.0.1:8080` 이고 `LB_API` 로 바꿀 수 있습니다.

```sh
LB_API=http://127.0.0.1:18080 npm run dev
```

Go 서버(`cmd/server`)를 먼저 실행해 두고, 브라우저에서 `http://localhost:3000` 으로 접속합니다. 같은 출처로 프록시하므로 로그인 쿠키가 그대로 동작합니다.

### 빌드 후 커밋

GUI 소스나 `cmd/server/README.md`(도움말 팝업 내용)를 바꿨다면 다시 빌드하고 결과물을 함께 커밋합니다.

```sh
npm run build
cd ..
git add web cmd/server/build
git commit
```

빌드 후 결과물에 외부 URL 참조가 없는지 확인합니다. (React 내부의 XML 네임스페이스, react.dev 오류 링크 문자열은 네트워크 요청이 아니므로 괜찮습니다)

```sh
grep -oE "https?://[a-z0-9./-]+" -r ../cmd/server/build | sort -u
```

## 폴더 구조

```
web/
├── index.html
├── vite.config.ts        빌드 출력 경로, 개발 서버 프록시
└── src/
    ├── main.tsx          진입점
    ├── App.tsx           로그인 상태, 해시 라우팅(#/traffic, #/lb, #/env), 헤더
    ├── api/              fetch 래퍼(client.ts), API 함수(lb.ts), 응답 타입(types.ts)
    ├── hooks/            useSSE(실시간 이벤트), useLiveData(상태 + 트래픽)
    ├── pages/            LoginPage, TrafficPage, LbConfigPage, EnvPage
    ├── components/       FlowDiagram(흐름도), RequestTable, ConfirmModal, HelpModal, Markdown
    ├── styles/           tokens.css(디자인 토큰), global.css
    └── utils/            format.ts
```

## 구현 메모

- **API**: 모든 호출은 `src/api/client.ts` 의 `request()` 를 거칩니다. `result` 가 0 이 아니면 `ApiError` 를 던지고, 6(세션 만료)이면 로그인 화면으로 보냅니다. 서버는 인증 실패를 HTTP 406 으로 돌려주므로 HTTP 상태가 아닌 `result` 로 판단합니다. 응답 형식은 `cmd/server/API.md` 참고.
- **실시간 데이터**: `/sse/connect` 의 `traffic`(1초 집계), `ha`, `backend` 이벤트를 받습니다. 상대 노드 하트비트 정보는 이벤트가 없어 `/api/status` 를 5초마다 다시 읽습니다.
- **라우팅**: 해시 라우팅을 씁니다. Go 서버의 `SpaHandlerRoot` 가 없는 경로를 `index.html` 로 돌려주지 않기 때문입니다.
- **도움말**: `cmd/server/README.md` 를 `?raw` 로 빌드 시 번들에 넣고, `components/Markdown.tsx`(라이브러리 없는 최소 렌더러)로 그립니다. README 를 고치면 다시 빌드해야 화면에 반영됩니다.
- **흐름도**: `components/FlowDiagram.tsx` 가 lb.json(리스너·규칙·풀·백엔드)으로 배치를 계산하고 SVG 로 그립니다. 선 굵기는 SSE `traffic` 의 `flows` 값입니다.
- **에셋**: `SpaHandlerRoot` 가 `.svg`, `.txt` 요청을 막으므로 아이콘·이미지 파일을 두지 않습니다. 아이콘이 필요하면 JSX 안에 SVG 로 넣습니다. 외부 CDN, 웹폰트는 쓰지 않습니다.
- **스타일**: 색상·간격·글자 크기는 `styles/tokens.css` 의 CSS 변수만 사용합니다.
- **의존성**: `react`, `react-dom` 만 런타임에 포함됩니다. 라이브러리를 추가하기 전에 꼭 필요한지 먼저 검토합니다.
