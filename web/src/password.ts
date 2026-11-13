// Count Unicode code points, matching the server's password length policy.
export function setupPasswordFeedback(password: string) {
  const length = Array.from(password).length;
  let error = '';
  if (length < 15) {
    const remaining = 15 - length;
    error = `Add ${remaining} more ${remaining === 1 ? 'character' : 'characters'} to reach the 15-character minimum.`;
  } else if (length > 128) {
    const excess = length - 128;
    error = `Remove ${excess} ${excess === 1 ? 'character' : 'characters'} to stay within the 128-character maximum.`;
  }
  return { length, error };
}
