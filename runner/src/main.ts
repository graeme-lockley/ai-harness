import { optionsFromEnv, runSession } from "./session";

process.exit(await runSession(optionsFromEnv(process.env)));
