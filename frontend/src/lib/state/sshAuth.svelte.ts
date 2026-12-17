import type { AuthPrompt } from "../../../bindings/scarp/internal/remote/models";

/**
 * Sign-in prompts ssh asks while connecting (password, key passphrase, one-time code, new
 * host key). The backend sends one at a time per host but several hosts can connect at once,
 * so they queue; a prompt the backend gave up on (timeout, ssh exited) is dropped by id.
 */
class SSHAuthPrompts {
  queue = $state<AuthPrompt[]>([]);

  get current(): AuthPrompt | null {
    return this.queue[0] ?? null;
  }

  add(p: AuthPrompt) {
    if (!this.queue.some((q) => q.id === p.id)) this.queue = [...this.queue, p];
  }

  remove(id: string) {
    this.queue = this.queue.filter((q) => q.id !== id);
  }
}

export const sshAuthPrompts = new SSHAuthPrompts();
