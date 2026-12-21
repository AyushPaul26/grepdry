/** Platform entry points stay out. */
export class Mail extends WorkerEntrypoint {
  fetch() {}
}

/** Sends mail through the provider. */
export class Mailer {
  /** Sends one message, retrying on rate limits. */
  async send(to: string): Promise<void> {}
  private sign() {}
}
