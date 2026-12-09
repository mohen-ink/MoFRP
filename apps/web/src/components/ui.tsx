import React, { useRef, useState } from 'react';
import { Check, Copy, X } from 'lucide-react';
import { copyText } from '@mofrp/shared';

export function Button({
  variant = 'primary',
  size = 'md',
  className = '',
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: 'primary' | 'secondary' | 'ghost' | 'danger';
  size?: 'sm' | 'md' | 'icon';
}) {
  const base =
    'inline-flex items-center justify-center gap-1.5 font-medium rounded-lg transition-colors duration-150 cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed select-none';
  const sizes = {
    sm: 'h-8 px-3 text-xs',
    md: 'h-9 px-3.5 text-[13px]',
    icon: 'h-8 w-8 p-0',
  }[size];
  const variants = {
    primary:
      'bg-[var(--accent-primary)] text-[var(--accent-primary-fg)] hover:bg-[var(--accent-primary-hover)]',
    secondary:
      'bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-subtle)] hover:bg-[var(--bg-subtle)]',
    ghost: 'text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]',
    danger:
      'bg-[var(--status-err-bg)] text-[var(--status-err)] border border-transparent hover:border-[var(--status-err)]/30',
  }[variant];

  return <button className={`${base} ${sizes} ${variants} ${className}`} {...props} />;
}

export function Card({
  className = '',
  children,
}: {
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <div
      className={`bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-xl ${className}`}
    >
      {children}
    </div>
  );
}

export function StatusBadge({
  status,
  label,
}: {
  status: 'ok' | 'warn' | 'err' | 'muted';
  label: string;
}) {
  const styles = {
    ok: 'bg-[var(--status-ok-bg)] text-[var(--status-ok)]',
    warn: 'bg-[var(--status-warn-bg)] text-[var(--status-warn)]',
    err: 'bg-[var(--status-err-bg)] text-[var(--status-err)]',
    muted: 'bg-[var(--status-muted-bg)] text-[var(--status-muted)]',
  }[status];

  const dot = {
    ok: 'bg-[var(--status-ok)]',
    warn: 'bg-[var(--status-warn)]',
    err: 'bg-[var(--status-err)]',
    muted: 'bg-[var(--status-muted)]',
  }[status];

  return (
    <span
      className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full text-[11px] font-medium ${styles}`}
    >
      <span className={`w-1.5 h-1.5 rounded-full ${dot}`} />
      {label}
    </span>
  );
}

export function ProtoBadge({ protocol }: { protocol: string }) {
  return (
    <span className="font-mono-num uppercase text-[11px] font-medium px-2 py-0.5 rounded bg-[var(--bg-subtle)] text-[var(--text-primary)] border border-[var(--border-subtle)]">
      {protocol}
    </span>
  );
}

export function Input({
  label,
  hint,
  className = '',
  ...props
}: React.InputHTMLAttributes<HTMLInputElement> & { label?: string; hint?: string }) {
  return (
    <label className="block space-y-1.5">
      {label && <span className="block text-xs font-medium text-[var(--text-secondary)]">{label}</span>}
      <input
        className={`w-full h-9 px-3 rounded-lg text-[13px] bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)] placeholder:text-[var(--text-muted)] transition-colors ${className}`}
        {...props}
      />
      {hint && <span className="block text-[11px] text-[var(--text-muted)]">{hint}</span>}
    </label>
  );
}

export function Select({
  label,
  hint,
  className = '',
  children,
  ...props
}: React.SelectHTMLAttributes<HTMLSelectElement> & { label?: string; hint?: string }) {
  return (
    <label className="block space-y-1.5">
      {label && <span className="block text-xs font-medium text-[var(--text-secondary)]">{label}</span>}
      <select
        className={`w-full h-9 px-3 rounded-lg text-[13px] bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-subtle)] focus:outline-none focus:border-[var(--text-primary)] transition-colors ${className}`}
        {...props}
      >
        {children}
      </select>
      {hint && <span className="block text-[11px] text-[var(--text-muted)]">{hint}</span>}
    </label>
  );
}

export function Switch({
  checked,
  onChange,
  disabled,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={`relative inline-flex h-5 w-9 shrink-0 items-center rounded-full transition-colors cursor-pointer disabled:opacity-45 ${
        checked ? 'bg-[var(--status-ok)]' : 'bg-[var(--border-strong)]'
      }`}
    >
      <span
        className={`inline-block h-3.5 w-3.5 transform rounded-full bg-white transition-transform ${
          checked ? 'translate-x-4.5' : 'translate-x-1'
        }`}
      />
    </button>
  );
}

export function Modal({
  open,
  title,
  onClose,
  children,
  width = 'max-w-lg',
}: {
  open: boolean;
  title: string;
  onClose: () => void;
  children: React.ReactNode;
  width?: string;
}) {
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/35 backdrop-blur-[2px]">
      <div
        className={`w-full ${width} bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-xl overflow-hidden shadow-lg`}
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-[var(--border-subtle)]">
          <h3 className="text-sm font-semibold text-[var(--text-primary)]">{title}</h3>
          <button
            onClick={onClose}
            className="p-1 rounded-md text-[var(--text-muted)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)] cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
        <div className="p-5 max-h-[80vh] overflow-y-auto">{children}</div>
      </div>
    </div>
  );
}

export function CopyButton({ text, label }: { text: string; label?: string }) {
  const [copied, setCopied] = useState(false);
  const timerRef = useRef<number | undefined>(undefined);

  const handleCopy = async () => {
    const ok = await copyText(text);
    if (ok) {
      setCopied(true);
      if (timerRef.current) window.clearTimeout(timerRef.current);
      timerRef.current = window.setTimeout(() => setCopied(false), 1500);
    } else {
      window.prompt('当前浏览器限制自动复制，请手动复制：', text);
    }
  };
  return (
    <button
      type="button"
      onClick={handleCopy}
      title={copied ? '已复制' : '复制'}
      className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[11px] text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-subtle)] transition-colors cursor-pointer"
    >
      {copied ? <Check className="w-3.5 h-3.5 text-[var(--status-ok)]" /> : <Copy className="w-3.5 h-3.5" />}
      {label && <span>{copied ? '已复制' : label}</span>}
    </button>
  );
}

export function EmptyState({ title, desc }: { title: string; desc?: string }) {
  return (
    <div className="py-12 text-center">
      <p className="text-sm font-medium text-[var(--text-primary)]">{title}</p>
      {desc && <p className="mt-1 text-xs text-[var(--text-muted)]">{desc}</p>}
    </div>
  );
}
