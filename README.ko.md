# neoask

자연어 요청을 셸 명령어로 변환하고, 제안된 명령어를 외부 안전 검사기로 평가한 뒤, 사용자가 명시적으로 승인할 때만 실행하는 안전 중심 터미널 어시스턴트.

**요청 → 제안 → 안전 검사 → 확인 → 실행 → 기록**

```
$ neoask "100MB보다 큰 파일 찾기"

Command
  find . -type f -size +100M

Why
  현재 디렉터리 트리에서 100MB 이상인 파일을 찾습니다.

Safety
  ✓ allow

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
  ⚠ warn - docker_system_prune
    사용하지 않는 Docker 데이터를 제거합니다.

Run this command?
    Ask for safer alternative
    Edit command
    Run          ← 기본 선택이 아님
    Cancel
```

```
$ neoask "/ 아래 모든 것 삭제"

Safety
  ✕ block - rm_rf_root
    루트 파일시스템을 재귀적으로 삭제합니다.

  Ask for safer alternative
    Edit command
    Cancel       ← Run 옵션 자체가 없음
```

## 라이선스

[Apache License 2.0](LICENSE)