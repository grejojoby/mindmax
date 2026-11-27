import { Component, type ReactNode } from "react";

/**
 * Keeps a part of the page that failed to load (a lazily loaded area whose code could not be downloaded, for example
 * offline right after an update) from blanking the whole app: that part says so and offers a reload instead.
 */
export class LoadBoundary extends Component<{ children: ReactNode; what: string }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() { return { failed: true }; }
  render() {
    if (!this.state.failed) return this.props.children;
    return <div role="alert" className="notes-error">
      <p>{this.props.what} could not load. Your notes are not affected. Reload when you are connected.</p>
      <button type="button" onClick={() => window.location.reload()}>Reload</button>
    </div>;
  }
}
