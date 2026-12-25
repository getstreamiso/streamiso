import { describe, expect, it } from "vitest";
import { libraryIcon, suggestLibraryIcon } from "./icons";

describe("the icon a library's name suggests", () => {
  it("reads the name in Portuguese and English, with or without accents", () => {
    expect(suggestLibraryIcon("Filmes", "video")).toBe("movie");
    expect(suggestLibraryIcon("Séries", "video")).toBe("tv");
    expect(suggestLibraryIcon("Desenhos das crianças", "video")).toBe("kids");
    expect(suggestLibraryIcon("Documentários", "video")).toBe("globe");
    expect(suggestLibraryIcon("Shows ao vivo", "video")).toBe("mic");
    expect(suggestLibraryIcon("Música", "music")).toBe("music");
    expect(suggestLibraryIcon("Kids Movies", "video")).toBe("kids");
  });

  it("falls back to the library's kind", () => {
    expect(suggestLibraryIcon("Coleção do João", "video")).toBe("movie");
    expect(suggestLibraryIcon("Coleção do João", "music")).toBe("music");
  });

  it("keeps the icon chosen, and ignores one it does not know", () => {
    expect(libraryIcon({ name: "Filmes", kind: "video", icon: "star" })).toBe("star");
    expect(libraryIcon({ name: "Filmes", kind: "video", icon: "rocket" })).toBe("movie");
  });
});
