import { useEffect, useRef } from 'react'
// 서버 실행 폴더의 README.md 를 빌드할 때 번들에 넣는다 (서버에 별도 요청 없음)
import readme from '../../../cmd/server/README.md?raw'
import { Markdown } from './Markdown'
import './ConfirmModal.css'
import './HelpModal.css'

// 사용법/소개(README.md)를 팝업으로 보여준다. Esc, 바깥 클릭, 닫기 버튼으로 닫힌다.
export function HelpModal({ onClose }: { onClose: () => void }) {
  const closeRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    const prev = document.activeElement as HTMLElement | null
    closeRef.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    document.body.style.overflow = 'hidden'
    return () => {
      window.removeEventListener('keydown', onKey)
      document.body.style.overflow = ''
      prev?.focus()
    }
  }, [onClose])

  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal help-modal" role="dialog" aria-modal="true" aria-label="도움말">
        <div className="help-head">
          <span className="small muted">도움말 · README.md</span>
          <button ref={closeRef} type="button" className="btn btn-sm" onClick={onClose}>
            닫기
          </button>
        </div>
        <div className="help-body">
          <Markdown source={readme} />
        </div>
      </div>
    </div>
  )
}
