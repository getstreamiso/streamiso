import { render } from "preact";
import { loadMe } from "../shared/session";
import { PlayerController } from "./controller";
import { Player } from "./Player";
import "./player.css";

// the user first, for the language of the controls
loadMe().then(() => {
  const ctl = new PlayerController();
  render(<Player ctl={ctl} />, document.getElementById("app")!);
  ctl.start();
});
