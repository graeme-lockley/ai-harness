// Lazy Mermaid chunk entry: configured with the same strict security level as the app and
// bundled separately so boards without diagrams never download the library.
import mermaid from "mermaid";

// Card bodies are agent-written and agents read steerable repo content, so Mermaid must not
// wire interactive handlers (click directives) or inject HTML labels.
mermaid.initialize({ startOnLoad: false, securityLevel: "strict" });

export default mermaid;
