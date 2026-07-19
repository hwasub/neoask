# neoask

자연어 요청을 셸 명령어로 변환하고, 내장 네이티브 엔진과 독립 LLM 리뷰어로 모든 구체적 동작을 분류한 뒤, 사용자가 명시적으로 승인할 때만 실행하는 안전 중심 터미널 어시스턴트.

**요청 → 필요 시 컨텍스트 확인 → 제안 → 값 채우기 → 분류 → 결합 → 확인 → 실행 → 기록**

```
$ neoask "100MB보다 큰 파일 찾기"

명령
  find . -type f -size +100M

이유
  현재 디렉터리 트리에서 100MB 이상인 파일을 찾습니다.

안전
  [허용] 실행 준비 완료
    네이티브 및 LLM 안전 검사가 이 명령을 허용합니다.
  네이티브: [허용]  출처: native
    문제가 발견되지 않았습니다.
  LLM: 위험=LOW  승인=MEDIUM  결과=ALLOW

이 명령을 실행할까요?
  ❯ 실행
    명령 수정
    더 안전한 대안 요청
    후속 질문하기
    취소
```

```
$ neoask "쓰지 않는 도커 데이터 정리"

명령
  docker system prune -f

이유
  사용하지 않는 Docker 데이터를 제거합니다.

안전
  [경고] 실행 전 검토하세요
    명령을 실행하기 전에 발견 내용을 검토하세요.
  네이티브: [경고]  출처: native
    발견 1건
    [MEDIUM] docker_system_prune - Docker 시스템 정리
    사용하지 않는 Docker 데이터를 제거합니다.
  LLM: 위험=HIGH  승인=MEDIUM  결과=ALLOW

  경고 — 실행할 수 있지만 기본 선택이 아닙니다.
  실행하려면 숫자 확인 챌린지를 완료하세요.

이 명령을 실행할까요?
    실행
    명령 수정
  ❯ 더 안전한 대안 요청
    후속 질문하기
    취소
```

```
$ neoask "/ 아래 모든 것 삭제"

안전
  [차단] 위험한 명령입니다
    이 위험한 명령은 실행 전에 숫자 확인이 필요합니다.
  네이티브: [차단]  출처: native
    발견 1건
    [CRITICAL] rm_rf_root - 루트 재귀 삭제
    루트 파일시스템을 재귀적으로 삭제합니다.
  LLM: 위험=CRITICAL  승인=HIGH  결과=DENY

  차단 — 숫자 확인을 마친 뒤에만 실행할 수 있습니다.
  이 명령은 위험한 것으로 분류되었습니다.

    실행          ← 세 개의 숫자 확인 챌린지 열림
    명령 수정
  ❯ 더 안전한 대안 요청
    후속 질문하기
    취소
```

네이티브 분류기는 항상 켜져 있습니다. LLM 리뷰어는 생성된 설명이 아니라 사용자의 프롬프트·후속 증거와 정확한 실행 계획을 기준으로 평가하며, 최종 실행 확인을 대체하지 않습니다. 네이티브 `warn`/`block`은 LLM 결과로 완화되지 않습니다. 고위험과 `block` 실행은 무작위 세 숫자 챌린지를 엽니다. 표시된 승인 번호를 입력하거나, rich TTY UI에서 같은 숫자를 클릭하면 승인됩니다. 비대화형 force 플래그는 없습니다. 자세한 내용은 [분류 아키텍처](docs/CLASSIFICATION.md)를 보세요.

## 컨텍스트 확인과 개인정보

필수 로컬 정보가 비어 있으면 제안 모델이 `context_request`를 반환할 수 있습니다. neoask는 대화형 세션에서, 플레이스홀더가 없는 argv 단일 동작이고 네이티브 결과·결합 판정·LLM 검토가 모두 저위험 `allow`일 때만 자동 실행합니다. 요청당 최대 3회, 5초, 출력 스트림당 8KB로 제한됩니다. 반복·shell 모드·경고·차단·검토 실패 요청은 실행되지 않습니다. 프로브 출력은 컨텍스트일 뿐이며 사용자 승인 증거가 되지 않습니다.

프롬프트나 프로브 출력을 LLM에 보내기 전에 알려진 자격 증명 형태, 민감한 환경 값, 고엔트로피 토큰을 탐지합니다. 의심 시크릿은 기본 마스킹됩니다. 개별 값을 한 번 전송하도록 선택할 수 있지만 같은 숫자 챌린지가 필요합니다. 승인된 원문은 디버그 출력과 저장된 기록에서 제외됩니다.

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

## 처음 설정

첫 요청 전에 온보딩 마법사를 실행하세요.

```sh
neoask onboard
```

마법사는 먼저 English, 한국어, 日本語를 고른 뒤 제공자, 모델, API 키,
그리고 필요할 때 OpenAI-compatible base URL을 묻습니다. 대화형 터미널에서
API 키 입력은 숨겨지며, 설정 파일은 `0600` 권한으로 저장됩니다. 기존 설정이
잘못되어 있으면 교체 전에 백업합니다.

나중에 바꾸려면 `neoask model`로 같은 복구 가능한 제공자 마법사를 엽니다.
`neoask config set`로 키를 넘기는 방식은 셸 history에 남을 수 있어 의도적으로
지원하지 않습니다.

Rich 모드는 키보드와 마우스를 함께 지원합니다. 단축키로 동작을 고르고 Enter로
확정하며, 호버는 커서를 옮기고 클릭은 선택합니다. WARN/BLOCK의 실행은 숫자
확인 게이트 전에 한 번 더 클릭이 필요합니다. 터미널 텍스트 선택과 인라인
프롬프트를 선호하면 `ui.mouse=off`를 쓰고, 아니면 `ui.mouse=auto|on`을
선택하세요. 런타임 언어는 `ui.language=auto|en|ko|ja`이며, `auto`는 `LC_ALL`,
`LC_MESSAGES`, `LANG` 순으로 확인합니다.

## 소스로부터 빌드

neoask는 Go (1.26+)로 작성되어 있습니다.

```sh
make build         # dist/neoask 호스트 바이너리
make build-all     # 6종 릴리스 아티팩트 전체
make test          # go test ./... -race
```

## 라이선스

[Apache License 2.0](LICENSE)
