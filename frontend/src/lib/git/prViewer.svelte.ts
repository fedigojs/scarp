/** The GitHub login the Pull Requests panel is signed in as (to offer Edit/Delete on own comments). */
export const prViewer = $state({ login: "" });

export function isOwn(author: string): boolean {
  return !!prViewer.login && author.toLowerCase() === prViewer.login.toLowerCase();
}
