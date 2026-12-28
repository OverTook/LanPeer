# lanpeer

같은 LAN에 있는 내 PC들, 그리고 한 PC 안의 여러 계정에 있는 Claude Code 세션을 내장 `ListAgents` / `SendMessage`로 서로 보이고 대화하게 하는 플러그인입니다. 같은 비밀값을 아는 PC는 모두 "나"로 취급합니다.

사내망에서 쓰기 전에, 포트를 열고 브로드캐스트하는 프로그램이 회사 보안 정책에 맞는지 확인하세요. 회사용과 개인용은 비밀값을 다르게 두세요.

## 설치 (PC마다)

필요한 것: Go 1.26 이상, Claude Code 2.1.224 이상(Windows 네이티브는 2.1.234 이상).

1. 저장소 폴더에서 실행 파일을 설치합니다. `lanpeer`가 PATH에 있어야 훅이 동작합니다(기본 위치 `~/go/bin`).

   ```
   go install .
   ```

2. 데몬을 서비스로 등록합니다. 필요한 방화벽 명령이 화면에 나오면 직접 실행하세요.

   ```
   lanpeer install
   ```

3. 비밀값을 만들어 모든 PC에 같은 값을 넣습니다.

   ```
   lanpeer keygen
   ```

4. Claude Code 안에서 플러그인을 설치하고, 묻는 창에 비밀값을 넣습니다. 한 PC에서 여러 계정을 쓰면 계정마다 설치합니다.

   ```
   /plugin marketplace add <이 저장소 경로>
   /plugin install lanpeer@lanpeer
   ```

5. 새 세션을 시작하고 `lanpeer doctor`로 점검합니다.

다른 OS용 빌드: `CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o lanpeer .`

업데이트할 때 Windows는 실행 중인 파일을 덮어쓸 수 없으니 `lanpeer uninstall` 뒤에 다시 설치하세요.

## 사용

Claude에게 "다른 PC 세션에 물어봐"처럼 말하면 됩니다. 원격 세션 이름은 `lanpeer-<PC 이름>-<4자리>`입니다.

전송 성공은 "받는 쪽 데몬이 세션 소켓에 썼다"는 뜻이며, 읽었다는 뜻이 아닙니다.

| 명령 | 하는 일 |
|---|---|
| `lanpeer status` | 데몬 상태와 이 PC의 세션 |
| `lanpeer peers` | LAN에서 찾은 세션 |
| `lanpeer inbox` | 보류된 메시지 (메모리에만 최대 100건, 데몬이 재시작되면 사라짐) |
| `lanpeer doctor` | 버전, 데몬, 포트, 방화벽, 피어 점검 |
| `lanpeer uninstall` | 서비스, 키, 현재 계정의 플러그인 제거 |

## 설정 (선택)

설정 폴더의 `config.toml`: Windows `%AppData%\lanpeer`, macOS `~/Library/Application Support/lanpeer`, Linux `~/.config/lanpeer`

```toml
peers = ["192.168.0.10:47801"]  # 브로드캐스트가 막힌 망에서 직접 지정
allow_bypass = false            # true면 아래 보류 규칙을 끔
udp_port = 47800                # 모든 PC가 같아야 함
tcp_port = 47801
bind = "0.0.0.0"
```

`peers`와 `allow_bypass`는 몇 초 안에 반영되고, 나머지는 `lanpeer install`을 다시 실행해야 반영됩니다.

## 보류 규칙과 한계

- `bypassPermissions` 세션과 권한 모드를 아직 모르는 세션(첫 입력 전)에는 주입하지 않고 보류합니다. 보류된 메시지는 나중에 자동으로 전달되지 않습니다.
- 권한 모드는 입력하거나 도구를 쓸 때 갱신됩니다. **쉬고 있는 세션을 bypass로 바꾸면 다음 입력 전까지는 이전 모드로 판단합니다.** Windows에는 Claude Code 쪽 승인 창도 없어서 그사이 온 메시지는 바로 들어갑니다. plan 모드는 bypass에서 바꾼 경우만 bypass로 취급합니다.
- macOS와 Linux에서는 `allow_bypass = true`여도 Claude Code가 bypass 세션에 승인 창을 띄웁니다. lanpeer는 `crossSessionInbound` 설정을 바꾸지 않습니다.
- 보낸 세션마다 분당 10건으로 제한하고, 1분 안에 반복된 같은 내용은 버립니다. 메시지는 최대 64KB입니다.
- 같은 PC에서는 설정 폴더(`CLAUDE_CONFIG_DIR`)가 다른 세션만 덧붙이고 `(this PC)`로 표시합니다. 설정 폴더가 같은 세션은 Claude Code가 직접 보여줍니다. 보류와 횟수 제한은 똑같이 적용됩니다.
- PC 사이의 시계가 60초 넘게 어긋나면 서로 보이지 않습니다. `lanpeer doctor`가 알려줍니다.
- 세션 소켓에 쓰는 줄 형식은 문서에 없어서 Claude Code 업데이트로 깨질 수 있습니다. 2.1.358에서 확인했습니다.

## 보안

- 비밀값에서 scrypt와 HKDF로 서명 키와 암호화 키를 만듭니다. 데몬은 유도된 키만 저장합니다. 비밀값 자체는 Claude Code의 자격 증명 저장소에 있습니다.
- 메시지는 XChaCha20-Poly1305로 암호화하고, 시각과 nonce로 재전송을 막습니다.
- 알림은 서명만 합니다. **PC 이름, 세션 4자리, 포트는 LAN에 평문으로 보입니다.** 작업 폴더 이름은 암호화합니다.
- 짧은 비밀번호는 캡처한 알림으로 오프라인 대입이 가능합니다. `lanpeer keygen`을 권합니다.

## OS별 참고

- **Windows**: 방화벽 규칙은 '개인' 네트워크에만 적용됩니다. 허용 창에서 취소하면 차단 규칙이 생겨 허용보다 우선합니다.
- **macOS**: 로컬 네트워크 접근과 수신 연결을 물으면 허용하세요.
- **Linux**: 로그아웃한 뒤에도 돌리려면 `loginctl enable-linger`를 실행하세요.
- **WSL2**: Windows와 별개의 PC로 취급합니다. NAT 모드에서는 LAN 탐색이 안 될 수 있으니 mirrored 모드를 쓰거나 `peers`를 지정하세요. NAT 안쪽으로 들어오는 연결은 `peers`로도 해결되지 않습니다.

## 제거

```
lanpeer uninstall
```

다른 계정에도 설치했다면 계정마다 `claude plugin uninstall lanpeer@lanpeer`를 실행합니다. 마켓플레이스 등록은 `claude plugin marketplace remove lanpeer`로 지웁니다. 직접 만든 `config.toml`과 방화벽 규칙은 남습니다.
