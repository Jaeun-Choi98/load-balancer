import { useState, type FormEvent } from 'react'
import { errorMessage } from '../api/client'
import { login } from '../api/lb'
import './LoginPage.css'

export function LoginPage({ onLogin }: { onLogin: () => void }) {
  const [id, setId] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await login(id, password)
      onLogin()
    } catch (err) {
      setError(errorMessage(err))
      setBusy(false)
    }
  }

  return (
    <main className="login">
      <form className="login-form" onSubmit={submit}>
        <h1>로드 밸런서 관리</h1>
        <div>
          <label className="label required" htmlFor="login-id">
            아이디
          </label>
          <input
            id="login-id"
            className="input"
            autoComplete="username"
            value={id}
            onChange={(e) => setId(e.target.value)}
            required
            autoFocus
          />
        </div>
        <div>
          <label className="label required" htmlFor="login-pw">
            비밀번호
          </label>
          <input
            id="login-pw"
            className="input"
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
          />
        </div>
        {error && (
          <p className="danger small" role="alert">
            {error}
          </p>
        )}
        <button className="btn btn-primary login-submit" type="submit" disabled={busy}>
          {busy ? '로그인 중…' : '로그인'}
        </button>
      </form>
    </main>
  )
}
