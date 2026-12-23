import { entry } from "./session";

process.exit(await entry(process.env));
