/** An error whose message is meant for the agent. */
export class ToolError extends Error {
  constructor(message, outcome = "failed") {
    super(message);
    this.outcome = outcome;
  }
}

/** A dialog in the tab keeps a tool from going on. */
export class DialogError extends ToolError {}
