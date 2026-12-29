import { useEffect, useState, type ReactNode } from 'react';
import { Keyboard, X } from 'lucide-react';

export interface ShortcutHelpModalProps {
  open: boolean;
  onClose: () => void;
  onTriggerAction?: (actionId: string) => void;
}

export interface OnboardingHintPillProps {
  onOpenHelp: () => void;
}

interface ShortcutRowDef {
  keys: string[];
  label: string;
  actionId?: string;
}

interface ShortcutGroupDef {
  title: string;
  rows: ShortcutRowDef[];
}

const ONBOARDING_DISMISSED_KEY = 'riftsensei.onboardingHintDismissed.v1';

const LEFT_GROUPS: ShortcutGroupDef[] = [
  {
    title: '时间轴与拐点',
    rows: [
      { keys: ['Space'], label: '播放 / 暂停时间轴', actionId: 'toggle_play' },
      { keys: ['1', '2', '3'], label: '跳转 Top-3 拐点并叠加矢量', actionId: 'jump_pivot_1' },
      { keys: ['←', '→'], label: '后退 / 前进 5 秒（Shift 为 15 秒）' },
      { keys: ['J', 'K'], label: '切换下一场 / 上一场对局' },
    ],
  },
  {
    title: '空间舞台与视图',
    rows: [
      { keys: ['Tab'], label: '按住查看 5v5 历史装备与未花金币', actionId: 'toggle_tab' },
      { keys: ['G'], label: '切换单局沙盘 / 跨对局进化画像', actionId: 'toggle_evolution' },
      { keys: ['V'], label: '切换全亮上帝视角 / 纯盲第一视角战争迷雾', actionId: 'toggle_fog' },
      { keys: ['M'], label: '切换石墨地形 / 极简线稿底图', actionId: 'toggle_terrain' },
      { keys: ['['], label: '展开 / 收起左侧对局栏', actionId: 'toggle_rail' },
    ],
  },
];

const RIGHT_GROUPS: ShortcutGroupDef[] = [
  {
    title: '导播、AI 与系统',
    rows: [
      { keys: ['Enter'], label: '触发官方 3D 回放导播（慢放定位）', actionId: 'seek_director' },
      { keys: ['F'], label: '舞台 AI 单帧解帧并绘制矢量', actionId: 'inspect_frame' },
      { keys: ['R'], label: '执行当前对局纯语义信条审片', actionId: 'run_audit' },
      { keys: ['S'], label: '打开同大区召唤师侦察浮层', actionId: 'open_scout' },
      { keys: ['⌘K'], label: '打开战术指令台与私人信条', actionId: 'open_cmd' },
      { keys: ['⌘,'], label: '打开 5 分栏设置中心', actionId: 'open_settings' },
      { keys: ['?'], label: '打开 / 关闭本快捷键速查面板' },
      { keys: ['Esc'], label: '关闭浮层或清除矢量标绘' },
    ],
  },
];

function renderKeys(keys: string[]): ReactNode {
  return (
    <span
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        gap: 3,
        flexShrink: 0,
      }}
    >
      {keys.map((k, idx) => (
        <span key={k} style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
          {idx > 0 && (
            <span style={{ fontSize: 10, color: 'var(--text-muted)' }}>/</span>
          )}
          <kbd className="kbd">{k}</kbd>
        </span>
      ))}
    </span>
  );
}

function renderGroup(
  group: ShortcutGroupDef,
  onSelect: (actionId: string) => void,
): ReactNode {
  return (
    <div key={group.title} style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
      <div
        style={{
          fontSize: 11,
          fontWeight: 560,
          letterSpacing: '0.02em',
          color: 'var(--text-muted)',
          padding: '0 6px 4px',
          borderBottom: '1px solid var(--hairline-subtle)',
          marginBottom: 2,
        }}
      >
        {group.title}
      </div>
      {group.rows.map((row) => {
        const keyId = `${group.title}-${row.keys.join('-')}`;
        if (row.actionId) {
          const actionId = row.actionId;
          return (
            <button
              key={keyId}
              type="button"
              onClick={() => onSelect(actionId)}
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 10,
                width: '100%',
                minHeight: 30,
                padding: '4px 6px',
                borderRadius: 'var(--radius-sm)',
                textAlign: 'left',
                transition: 'background-color var(--t-fast) var(--ease-out)',
              }}
              onMouseEnter={(e) => {
                e.currentTarget.style.backgroundColor = 'var(--bg-hover)';
              }}
              onMouseLeave={(e) => {
                e.currentTarget.style.backgroundColor = 'transparent';
              }}
            >
              <span
                style={{
                  fontSize: 12,
                  color: 'var(--text-primary)',
                  minWidth: 0,
                }}
              >
                {row.label}
              </span>
              {renderKeys(row.keys)}
            </button>
          );
        }
        return (
          <div
            key={keyId}
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 10,
              minHeight: 30,
              padding: '4px 6px',
              borderRadius: 'var(--radius-sm)',
            }}
          >
            <span
              style={{
                fontSize: 12,
                color: 'var(--text-secondary)',
                minWidth: 0,
              }}
            >
              {row.label}
            </span>
            {renderKeys(row.keys)}
          </div>
        );
      })}
    </div>
  );
}

export function ShortcutHelpModal({
  open,
  onClose,
  onTriggerAction,
}: ShortcutHelpModalProps) {
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [open, onClose]);

  if (!open) return null;

  const handleAction = (actionId: string) => {
    onTriggerAction?.(actionId);
    onClose();
  };

  return (
    <div
      className="modal-backdrop centered"
      role="dialog"
      aria-modal="true"
      aria-label="快捷键速查"
      onClick={onClose}
    >
      <div
        className="cmd-palette"
        style={{
          maxWidth: 580,
          maxHeight: 'min(540px, 84vh)',
          background: 'var(--bg-glass-strong)',
        }}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="modal-header">
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Keyboard size={14} strokeWidth={1.5} style={{ color: 'var(--text-secondary)' }} />
            <span style={{ fontSize: 13, fontWeight: 560, color: 'var(--text-primary)' }}>
              快捷键速查
            </span>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>
              点击高亮行可直接触发
            </span>
          </div>
          <button
            type="button"
            className="btn-icon"
            onClick={onClose}
            aria-label="关闭快捷键速查"
          >
            <X size={14} strokeWidth={1.5} />
          </button>
        </div>

        <div
          className="rs-scroll"
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
            gap: 18,
            padding: '14px 16px 16px',
          }}
        >
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16, minWidth: 0 }}>
            {LEFT_GROUPS.map((g) => renderGroup(g, handleAction))}
          </div>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16, minWidth: 0 }}>
            {RIGHT_GROUPS.map((g) => renderGroup(g, handleAction))}
          </div>
        </div>

        <div className="modal-footer">
          <span>在输入框内键入时单键快捷键自动暂停</span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
            <kbd className="kbd">Esc</kbd>
            <span>关闭</span>
          </span>
        </div>
      </div>
    </div>
  );
}

function readOnboardingDismissed(): boolean {
  try {
    return window.localStorage.getItem(ONBOARDING_DISMISSED_KEY) === '1';
  } catch {
    return false;
  }
}

export function OnboardingHintPill({ onOpenHelp }: OnboardingHintPillProps) {
  const [dismissed, setDismissed] = useState<boolean>(() => readOnboardingDismissed());

  if (dismissed) return null;

  const handleDismiss = () => {
    setDismissed(true);
    try {
      window.localStorage.setItem(ONBOARDING_DISMISSED_KEY, '1');
    } catch {
      // Ignore storage quota or privacy-mode errors
    }
  };

  return (
    <div
      style={{
        position: 'absolute',
        left: 14,
        bottom: 14,
        zIndex: 11,
        display: 'inline-flex',
        alignItems: 'center',
        gap: 6,
        height: 28,
        padding: '0 6px 0 10px',
        borderRadius: 'var(--radius-full)',
        background: 'var(--bg-glass)',
        backdropFilter: 'blur(16px)',
        WebkitBackdropFilter: 'blur(16px)',
        border: '1px solid var(--hairline)',
        color: 'var(--text-secondary)',
        fontSize: 11,
        whiteSpace: 'nowrap',
        maxWidth: 'calc(100% - 220px)',
        overflow: 'hidden',
      }}
    >
      <span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>
        <span className="mono" style={{ color: 'var(--text-primary)' }}>1/2/3</span> 拐点推演 ·{' '}
        <span className="mono" style={{ color: 'var(--text-primary)' }}>V</span> 纯盲迷雾 ·{' '}
        <span className="mono" style={{ color: 'var(--text-primary)' }}>Tab</span> 伤转装备 ·{' '}
        <span className="mono" style={{ color: 'var(--text-primary)' }}>G</span> 进化画像 ·
      </span>
      <button
        type="button"
        onClick={onOpenHelp}
        style={{
          display: 'inline-flex',
          alignItems: 'center',
          gap: 3,
          height: 20,
          padding: '0 6px',
          borderRadius: 'var(--radius-full)',
          color: 'var(--text-primary)',
          fontSize: 11,
          fontWeight: 500,
          background: 'rgba(255, 255, 255, 0.06)',
          border: '1px solid var(--hairline)',
          transition: 'background-color var(--t-fast) var(--ease-out)',
          flexShrink: 0,
        }}
        onMouseEnter={(e) => {
          e.currentTarget.style.backgroundColor = 'rgba(255, 255, 255, 0.12)';
        }}
        onMouseLeave={(e) => {
          e.currentTarget.style.backgroundColor = 'rgba(255, 255, 255, 0.06)';
        }}
      >
        <span className="mono">?</span>
        <span>键位</span>
      </button>
      <button
        type="button"
        onClick={handleDismiss}
        aria-label="关闭提示"
        className="btn-icon"
        style={{
          width: 18,
          height: 18,
          borderRadius: 'var(--radius-full)',
          flexShrink: 0,
        }}
      >
        <X size={11} strokeWidth={1.5} />
      </button>
    </div>
  );
}
