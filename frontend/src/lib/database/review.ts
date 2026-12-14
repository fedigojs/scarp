/**
 * Why a console statement needs a confirmation before it runs, or "" when it doesn't.
 * The check itself failing must not let a statement through unasked (it is the guard for
 * production connections): then the user is asked too.
 */
export async function destructiveReason(
  statement: string,
  review: (statement: string) => Promise<string>,
): Promise<string> {
  try {
    return (await review(statement)) ?? "";
  } catch (err) {
    return `Scarp could not check whether this statement is destructive (${String(err)}).`;
  }
}
