import { Component } from 'react';
import type { ReactNode } from 'react';
import { ErrorPage } from '../../pages/system/ErrorPage';

interface Props {
  children: ReactNode;
  /**
   * The page this boundary is showing (the path). When it changes the error is
   * cleared: without it, after one page crashed the error page stayed up on
   * every page the sidebar led to, until the browser was reloaded.
   */
  resetKey?: unknown;
}

interface State {
  hasError: boolean;
  error: Error | null;
  resetKey: unknown;
}

export class ErrorBoundary extends Component<Props, State> {
  public state: State = {
    hasError: false,
    error: null,
    resetKey: this.props.resetKey,
  };

  public static getDerivedStateFromError(error: Error): Partial<State> {
    return { hasError: true, error };
  }

  public static getDerivedStateFromProps(props: Props, state: State): Partial<State> | null {
    if (props.resetKey !== state.resetKey) return { hasError: false, error: null, resetKey: props.resetKey };
    return null;
  }

  // No componentDidCatch: React logs and reports what a boundary caught
  // through the root's onCaughtError (src/lib/errorReporter.ts).

  public render() {
    if (this.state.hasError && this.state.error) {
      return (
        <ErrorPage 
          error={this.state.error} 
          reset={() => this.setState({ hasError: false, error: null })} 
        />
      );
    }

    return this.props.children;
  }
}


