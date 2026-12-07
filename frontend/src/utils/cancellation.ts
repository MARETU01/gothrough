/** Transport cancellation detection without UI translation dependencies. */
export function isCanceledError(error: unknown): boolean {
  return typeof error === 'object' && error !== null && 'name' in error && error.name === 'AbortError';
}
