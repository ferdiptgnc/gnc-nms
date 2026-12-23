import { useId, type ReactNode } from "react";

/** Panel is a titled box: head (title, short note, actions) over its body. `flush` drops the body padding for tables and lists. */
export function Panel({ title, sub, actions, children, flush }: { title: ReactNode; sub?: ReactNode; actions?: ReactNode; children: ReactNode; flush?: boolean }) {
  const id = useId();
  return (
    <section className="pnl" aria-labelledby={id}>
      <header className="pnl-head">
        <h2 id={id}>{title}</h2>
        {sub && <p className="pnl-sub">{sub}</p>}
        {actions && <div className="pnl-actions">{actions}</div>}
      </header>
      <div className={flush ? "pnl-body pnl-flush" : "pnl-body"}>{children}</div>
    </section>
  );
}
