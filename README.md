<div align="center">

# 🛰️ lanpeer

**내 PC들의 Claude Code 세션이 서로 대화하게 해주는 플러그인**

같은 LAN의 다른 PC든, 한 PC 안의 다른 계정이든<br>
내장 `ListAgents` / `SendMessage`로 바로 보이고 바로 말을 겁니다.

![Claude Code](https://img.shields.io/badge/Claude_Code-2.1.224+-D97757?logo=claude&logoColor=white)
![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)
![Platform](https://img.shields.io/badge/Windows_·_macOS_·_Linux-444)
![Encryption](https://img.shields.io/badge/XChaCha20--Poly1305-2E7D32)

[설치](#-설치) · [사용](#-사용) · [설정](#%EF%B8%8F-설정) · [보류 규칙](#-보류-규칙) · [보안](#-보안) · [문제 해결](#-문제-해결) · [제거](#-제거)

</div>

---

Claude가 `ListAgents`를 부르면 다른 PC와 다른 계정의 세션이 목록에 함께 나옵니다.

```text
Sessions on the user's other PCs, or under another account on this PC (send with SendMessage, using the exact name as `to`):
  lanpeer-macbook-f96e  ·  api-server
  lanpeer-desktop-0973  ·  web-client (this PC)
```

## ✨ 특징

| | |
|---|---|
| 🔌 **새 도구 없음** | Claude가 이미 쓰는 `ListAgents`와 `SendMessage`를 그대로 씁니다 |
| 👥 **계정 무관** | 같은 비밀값만 넣으면 계정이 달라도 연결됩니다 |
| 📡 **자동 탐색** | 같은 LAN에 있으면 몇 초 안에 찾습니다. 막힌 망에서는 주소를 직접 지정합니다 |
| 🔒 **암호화** | 메시지와 작업 폴더 이름을 암호화하고 재전송을 막습니다 |
| ✋ **bypass 보호** | 권한 확인을 끈 세션에는 메시지를 넣지 않고 보류합니다 |
| 📦 **실행 파일 하나** | 데몬, 훅, CLI가 `lanpeer` 하나에 들어 있습니다 |

## 🧭 동작 방식

```mermaid
flowchart LR
  subgraph A["💻 PC A"]
    S1["Claude Code 세션"] -- 훅 --> D1["lanpeer 데몬"]
  end
  subgraph B["🖥️ PC B"]
    D2["lanpeer 데몬"] -- "소켓 / 파이프" --> S2["Claude Code 세션"]
  end
  D1 <== "LAN · 암호화" ==> D2
```

답장은 반대 방향으로 똑같이 흐릅니다. 데몬이 꺼져 있으면 Claude Code의 원래 결과를 그대로 둡니다.

## 🚀 설치

**PC마다** 진행합니다. Go 1.26 이상, Claude Code 2.1.224 이상(Windows 네이티브는 2.1.234 이상)이 필요합니다.

> [!IMPORTANT]
> 포트를 열고 브로드캐스트하는 프로그램입니다. 사내망에서 쓰기 전에 회사 보안 정책에 맞는지 확인하고, 회사용과 개인용은 비밀값을 다르게 두세요.

**1. 실행 파일 설치.** `lanpeer`가 PATH에 있어야 훅이 동작합니다(기본 위치 `~/go/bin`).

```sh
git clone https://github.com/OverTook/LanPeer.git
cd LanPeer
go install .
```

**2. 데몬을 서비스로 등록.** 방화벽 명령이 나오면 직접 실행하세요.

```sh
lanpeer install
```

**3. 비밀값 만들기.** 한 번만 만들어 모든 PC와 계정에 같은 값을 씁니다.

```sh
lanpeer keygen
```

**4. 플러그인 설치.** Claude Code 안에서 실행하고, 묻는 창에 비밀값을 넣습니다. 여러 계정을 쓰면 계정마다 설치합니다.

```text
/plugin marketplace add OverTook/LanPeer
/plugin install lanpeer@lanpeer
```

**5. 점검.** 새 세션을 시작한 뒤 실행합니다.

```sh
lanpeer doctor
```

<details>
<summary>다른 OS용 빌드와 업데이트</summary>

<br>

```sh
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o lanpeer .
```

Windows는 실행 중인 파일을 덮어쓸 수 없으니, 업데이트할 때는 `lanpeer uninstall` 뒤에 다시 설치하세요.

</details>

## 💬 사용

Claude에게 평소처럼 말하면 됩니다.

> 맥북 세션에 API 응답 형식이 바뀌었는지 물어봐줘

원격 세션 이름은 `lanpeer-<PC 이름>-<4자리>`입니다.

> [!NOTE]
> 전송 성공은 "받는 쪽 데몬이 세션 소켓에 썼다"는 뜻입니다. 읽었다는 뜻이 아닙니다.

| 명령 | 하는 일 |
|---|---|
| `lanpeer status` | 데몬 상태와 이 PC의 세션 |
| `lanpeer peers` | LAN에서 찾은 세션 |
| `lanpeer inbox` | 보류된 메시지. 메모리에만 최대 100건 두며 데몬이 재시작되면 사라집니다 |
| `lanpeer doctor` | 버전, 데몬, 포트, 방화벽, 피어 점검 |
| `lanpeer keygen` | 무작위 비밀값 생성 |
| `lanpeer install` / `uninstall` | 서비스 등록 / 전체 제거 |

## ⚙️ 설정

없어도 동작합니다. 필요하면 아래 위치에 `config.toml`을 만드세요.

| OS | 위치 |
|---|---|
| Windows | `%AppData%\lanpeer` |
| macOS | `~/Library/Application Support/lanpeer` |
| Linux | `~/.config/lanpeer` |

```toml
peers = ["192.168.0.10:47801"]  # 브로드캐스트가 막힌 망에서 직접 지정
allow_bypass = false            # true면 보류 규칙을 끔
udp_port = 47800                # 모든 PC가 같아야 함
tcp_port = 47801
bind = "0.0.0.0"
```

`peers`와 `allow_bypass`는 몇 초 안에 반영됩니다. 나머지는 `lanpeer install`을 다시 실행해야 반영됩니다.

## ✋ 보류 규칙

| 받는 세션의 상태 | 처리 |
|---|---|
| default, acceptEdits, auto, dontAsk, plan | 바로 전달 |
| `bypassPermissions` 또는 거기서 바꾼 plan | 보류 |
| 권한 모드를 아직 모름 (첫 입력 전) | 보류 |

보류된 메시지는 `lanpeer inbox`에서 볼 수 있고, 나중에 자동으로 전달되지 않습니다.

> [!WARNING]
> 권한 모드는 입력하거나 도구를 쓸 때 갱신됩니다. **쉬고 있는 세션을 bypass로 바꾸면 다음 입력 전까지는 이전 모드로 판단합니다.** Windows에는 Claude Code 쪽 승인 창도 없어서 그사이 온 메시지는 바로 들어갑니다.

- macOS와 Linux에서는 `allow_bypass = true`여도 Claude Code가 bypass 세션에 승인 창을 띄웁니다. lanpeer는 `crossSessionInbound` 설정을 바꾸지 않습니다.
- 루프를 막기 위해 보낸 세션마다 분당 10건으로 제한하고, 1분 안에 반복된 같은 내용은 버립니다.
- 메시지는 최대 64KB입니다.

## 🔒 보안

같은 비밀값을 아는 기기는 모두 "나"로 취급합니다.

| 정보 | LAN에서 |
|---|---|
| 메시지 본문, 작업 폴더 이름 | 🔒 암호화 (XChaCha20-Poly1305) |
| PC 이름, 세션 4자리, 포트 | 👀 **평문으로 보임** (서명만 함) |
| 비밀값 | 🚫 보내지 않음 |

- 비밀값에서 scrypt와 HKDF로 서명 키와 암호화 키를 만듭니다. 데몬은 유도된 키만 저장하고, 비밀값은 Claude Code의 자격 증명 저장소에 있습니다.
- 시각과 nonce를 검사해 재전송된 패킷을 거절합니다.
- 짧은 비밀번호는 캡처한 알림으로 오프라인 대입이 가능합니다. `lanpeer keygen`을 권합니다.

## 🩺 문제 해결

먼저 `lanpeer doctor`를 실행하세요.

<details>
<summary><b>다른 PC가 안 보여요</b></summary>

<br>

- 비밀값이 모든 PC에서 같은지 확인하세요. 데몬은 PC당 키를 하나만 저장하므로, 한 PC에서 계정마다 다른 값을 넣으면 마지막에 시작한 세션의 값으로 바뀝니다.
- PC 사이의 시계가 60초 넘게 어긋나면 서로 보이지 않습니다.
- 브로드캐스트가 막힌 망이라면 `peers`에 상대 주소를 지정하세요.

</details>

<details>
<summary><b>같은 PC의 세션이 lanpeer 이름으로 안 나와요</b></summary>

<br>

설정 폴더(`CLAUDE_CONFIG_DIR`)가 다른 세션만 덧붙입니다. 설정 폴더가 같은 세션은 Claude Code가 직접 보여줍니다.

</details>

<details>
<summary><b>OS별 참고</b></summary>

<br>

- **Windows**: 방화벽 규칙은 '개인' 네트워크에만 적용됩니다. 허용 창에서 취소하면 차단 규칙이 생겨 허용보다 우선합니다.
- **macOS**: 로컬 네트워크 접근과 수신 연결을 물으면 허용하세요.
- **Linux**: 로그아웃한 뒤에도 돌리려면 `loginctl enable-linger`를 실행하세요.
- **WSL2**: Windows와 별개의 PC로 취급합니다. NAT 모드에서는 LAN 탐색이 안 될 수 있으니 mirrored 모드를 쓰거나 `peers`를 지정하세요. NAT 안쪽으로 들어오는 연결은 `peers`로도 해결되지 않습니다.

</details>

## 🧪 확인된 환경

Claude Code 2.1.358에서 가짜 API 서버로 시험했습니다.

| 환경 | 상태 |
|---|---|
| Windows 11, Linux(컨테이너) | ✅ 목록, 전송, 답장 확인 |
| Windows의 LAN 자동 탐색 | ⚠️ 미확인 (`peers` 지정으로만 확인) |
| macOS | ⚠️ 빌드만 확인 |

세션 소켓에 쓰는 줄 형식은 공식 문서에 없어서 Claude Code 업데이트로 깨질 수 있습니다.

## 🧹 제거

```sh
lanpeer uninstall
```

서비스, 키, 현재 계정의 플러그인을 지웁니다. 남는 것은 직접 정리하세요.

- 다른 계정의 플러그인: 계정마다 `claude plugin uninstall lanpeer@lanpeer`
- 마켓플레이스 등록: `claude plugin marketplace remove lanpeer`
- 직접 만든 `config.toml`과 방화벽 규칙
