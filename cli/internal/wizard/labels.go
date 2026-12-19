package wizard

import "strings"

func (m model) label(id string) string {
	if strings.HasPrefix(id, "suite") {
		return "평가 모음"
	}
	labels := map[string]string{
		"name": "실행 이름", "credential": "인증 정보", "concurrency": "동시 실행 수",
		"output": "실행 결과 폴더", "cache": "모음 캐시 폴더", "scratch": "임시 작업 폴더",
		"archive": "이미지 보관 폴더", "volume": "패키지 캐시 폴더", "docker": "실행 Docker 엔진",
		"model": "모델 핸들", "effort": "추론 강도", "samples": "케이스별 표본 수",
		"timeout": "제한 시간(초)", "retry": "인프라 재시도", "add-suite": "+ 평가 모음 추가",
		"codex-version": "Codex 버전", "agent-deadline": "에이전트 제한(초)",
		"input-stop": "관측 입력 중단", "output-stop": "관측 출력 중단", "total-stop": "관측 전체 중단",
	}
	if id == "credential" && m.draft.AuthMode == AuthFile {
		return "auth.json 파일"
	}
	return labels[id]
}

func (m model) authLabel() string {
	switch m.draft.AuthMode {
	case AuthFile:
		return "auth.json 파일"
	case CodexKey:
		return "Codex API key"
	case CodexToken:
		return "Codex access token"
	case OpenAIKey:
		return "OpenAI API key"
	default:
		return "인증 방식 선택"
	}
}

func (m model) help() string {
	id := m.fields()[m.focus]
	if strings.HasPrefix(id, "suite") {
		return "로컬 모음 폴더 또는 HTTPS 주소 · Ctrl+O 선택 · Ctrl+N 추가 · Ctrl+D 삭제"
	}
	switch id {
	case "auth":
		return "Enter, Space 또는 ←→로 인증 방식을 바꿉니다."
	case "credential":
		switch m.draft.AuthMode {
		case CodexKey:
			return "Codex API key를 입력합니다. 비우면 CODEX_API_KEY를 사용합니다."
		case CodexToken:
			return "Codex access token을 입력합니다. 비우면 CODEX_ACCESS_TOKEN을 사용합니다."
		case OpenAIKey:
			return "OpenAI API key를 입력합니다. 비우면 OPENAI_API_KEY를 사용합니다."
		default:
			return "기존 auth.json 파일을 입력하거나 Ctrl+O로 선택합니다. 내용은 표시하지 않습니다."
		}
	case "concurrency":
		return "모든 평가 모음이 함께 사용하는 최대 동시 에이전트 수입니다."
	case "model":
		return "공급자가 지원하는 모델 핸들을 그대로 입력합니다."
	case "effort":
		return "추론 강도를 입력합니다(예: low, medium, high, xhigh)."
	case "execution":
		return "full: 모델 평가 · dry_run: 인프라 확인 · oracle_run: 기준 답안 실행"
	case "target":
		return "auto는 선택한 Docker 엔진의 네이티브 플랫폼입니다. 다른 플랫폼을 명시하면 에뮬레이션입니다."
	case "profile":
		return "ordinary는 기존 실행, clean은 auth.json·정확한 Codex 버전·사용자 정의 바인드 0개를 요구합니다."
	case "codex-version":
		return "ordinary는 비어 있지 않은 요청값을, clean은 정확한 숫자 버전을 사용합니다. 가용성을 자동 조회하지 않습니다."
	case "agent-deadline":
		return "에이전트 실행만 중단할 선택 제한 시간입니다. 비워 두거나 0이면 사용하지 않습니다."
	case "input-stop":
		return "관측된 누적 입력 토큰이 이 값에 도달하면 중단합니다. 관측 간격만큼 초과할 수 있습니다."
	case "output-stop":
		return "관측된 누적 출력 토큰이 이 값에 도달하면 중단합니다. 관측 간격만큼 초과할 수 있습니다."
	case "total-stop":
		return "관측된 누적 전체 토큰이 이 값에 도달하면 중단합니다. 미관측 사용량을 0으로 간주하지 않습니다."
	case "archive":
		return "준비된 이미지 아카이브를 보관할 선택 폴더입니다. Docker 디스크 위치와 다릅니다."
	case "volume":
		return "케이스 컨테이너가 함께 사용할 패키지와 npm 캐시 폴더입니다. 임의 데이터 폴더가 아닙니다."
	case "output":
		return "실행 기록과 결과 파일을 저장할 폴더입니다. Ctrl+O로 선택할 수 있습니다."
	case "cache":
		return "받은 평가 모음을 다시 사용할 로컬 캐시 폴더입니다."
	case "scratch":
		return "준비 중 임시 파일을 둘 작업 폴더입니다."
	case "docker":
		return "선택한 Docker 엔진의 컨텍스트 이름입니다. Ctrl+O로 실제 목록을 읽으며 전역 컨텍스트를 바꾸지 않습니다."
	case "prepare":
		return "현재 인증, 모음, 준비 저장소와 Docker 설정으로 명시적으로 준비합니다."
	case "start":
		return "현재 실행 설정과 일치하는 준비 결과가 있을 때 실행합니다."
	case "cancel":
		return "설정을 종료합니다. Esc는 편집 또는 선택 상태만 닫습니다."
	case "confirm":
		return "←→로 선택 · Enter로 확정 · Esc로 경로를 그대로 두고 돌아갑니다."
	default:
		return "Enter로 편집 · Tab으로 다음 항목 · Esc로 편집 종료"
	}
}
