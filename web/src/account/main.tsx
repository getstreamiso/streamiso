// The account pages, one bundle: /setup (the first run), /login, and /account (one's profile and, for an
// administrator, the users).
import { render } from "preact";
import { loadMe } from "../shared/session";
import { Account } from "./Account";
import { Login } from "./Login";
import { Setup } from "./Setup";
import "../library/library.css";
import "./account.css";

const app = document.getElementById("app")!;
const path = window.location.pathname;
if (path === "/setup") render(<Setup />, app);
else if (path === "/login") render(<Login />, app);
else loadMe().then((me) => render(<Account me={me} />, app));
