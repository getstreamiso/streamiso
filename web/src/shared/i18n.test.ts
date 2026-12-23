import { afterEach, describe, expect, it } from "vitest";
import { answerText } from "./api";
import { LANGS, pickLang, setLang, t, tn } from "./i18n";
import { en } from "./locales/en";

const names = (text: string) => (text.match(/\{\w+\}/g) || []).sort();

describe("translations", () => {
  afterEach(() => setLang("en"));

  it("name the same values as the English texts", () => {
    for (const [lang, dict] of Object.entries(LANGS)) {
      for (const key of Object.keys(en) as (keyof typeof en)[]) {
        expect(names(dict[key]), lang + " " + key).toEqual(names(en[key]));
      }
    }
  });

  it("follow the browser's language", () => {
    expect(pickLang(["pt-BR", "en-US"])).toBe("pt-BR");
    expect(pickLang(["pt-PT"])).toBe("pt-BR");
    expect(pickLang(["de-DE", "en-GB"])).toBe("en");
    expect(pickLang(["fr"])).toBe("en");
    expect(pickLang([])).toBe("en");
  });

  it("put values in and count", () => {
    setLang("pt-BR");
    expect(t("seasonHeading", { name: "Friends", n: 2 })).toBe("Friends – Temporada 2");
    expect(tn("discs", 1)).toBe("1 disco");
    expect(tn("discs", 3)).toBe("3 discos");
    expect(tn("pk.alsoSeason", 2)).toBe("Usar também nos outros 2 discos desta temporada");
  });

  it("translate the API's errors by their code, or show the API's message", () => {
    setLang("pt-BR");
    expect(answerText({ error: "Year: use a value between 1888 and 2100", code: "out_of_range", params: { field: "year", min: 1888, max: 2100 } }))
      .toBe("Ano: use um valor entre 1888 e 2100");
    expect(answerText({ error: "Lookup failed: HTTP Error 401: Unauthorized", code: "lookup_failed", params: { detail: "HTTP Error 401: Unauthorized" } }))
      .toBe("A busca falhou: HTTP Error 401: Unauthorized");
    expect(answerText({ error: "Something new", code: "brand_new_code" })).toBe("Something new");
    expect(answerText({ error: "Older server" })).toBe("Older server");
  });
});
