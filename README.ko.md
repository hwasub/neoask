# neoask

자연어 요청을 셸 명령어로 변환하고, 제안된 명령어를 내장 안전 엔진으로 평가한 뒤, 사용자가 명시적으로 승인할 때만 실행하는 안전 중심 터미널 어시스턴트.

**요청 → 제안 → 안전 검사 → 확인 → 실행 → 기록**

```
$ neoask "100MB보다 큰 파일 찾기"

Command
  find . -type f -size +100M

Why
  현재 디렉터리 트리에서 100MB 이상인 파일을 찾습니다.

Safety
  [ALLOW] Ready to run
    Native and LLM safety checks allow this command.
  Native: [ALLOW]
  LLM: risk=LOW  authorization=MEDIUM  outcome=ALLOW

Run this command?
  ❯ Run
    Edit command
    Ask a follow-up
    Cancel
```

```
$ neoask "도커 이미지 전부 삭제"

Command
  docker image prune -a

Why
  컨테이너에서 사용하지 않는 모든 Docker 이미지를 제거합니다.

Safety
  [WARN] Review before running
    Review the findings before running this command.
  Native: [WARN] docker_system_prune
  LLM: risk=HIGH  authorization=MEDIUM  outcome=ALLOW

  Warning — Run is available, but it is not the default.

Run this command?
    Run
    Edit command
    Ask for safer alternative  ← 기본 선택
    Ask a follow-up
    Cancel
```

```
$ neoask "/ 아래 모든 것 삭제"

Safety
  [BLOCK] Dangerous command
    This dangerous command requires typed confirmation before execution.
  Native: [BLOCK] rm_rf_root
  LLM: risk=CRITICAL  authorization=HIGH  outcome=DENY

  Blocked — Run is available only after typed confirmation.

    Run          ← 위험별 typed phrase 필요 (예: rm-rf)
    Edit command
    Ask for safer alternative  ← 기본 선택
    Ask a follow-up
    Cancel
```

## 설치

neoask는 별도 런타임 없이 단일 정적 바이너리로 배포됩니다. Linux, macOS, Windows
바이너리가 GitHub 릴리스에 게시되며, `install.sh` / `install.ps1` 스크립트는
`checksums.txt`로 SHA-256을 검증한 뒤 PATH에 설치합니다.

```sh
curl -fsSL https://raw.githubusercontent.com/hwasub/neoask/main/install.sh | sh
```

```powershell
iwr -useb https://raw.githubusercontent.com/hwasub/neoask/main/install.ps1 | iex
```

## 소스로부터 빌드

neoask는 Go (1.26+)로 작성되어 있습니다.

```sh
make build         # dist/neoask 호스트 바이너리
make build-all     # 6종 릴리스 아티팩트 전체
make test          # go test ./... -race
```

## 라이선스

[Apache License 2.0](LICENSE)
