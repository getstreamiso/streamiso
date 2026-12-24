import { render } from "preact";
import { loadMe } from "../shared/session";
import { Library } from "./Library";
import "./library.css";

loadMe().then((me) => render(<Library me={me} />, document.getElementById("app")!));
