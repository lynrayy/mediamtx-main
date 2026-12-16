"use strict";

/**
 * Localization for questStreamReciever pages.
 *
 * - Language packs live in the "lang" folder next to the exe
 *   (en.json, ru.json, ...; discovered by the server at /lang/list.json).
 * - A switcher (flag + language code, top-right corner) is injected into
 *   every page; the chosen language is stored in localStorage.
 * - Default language is English unless the user picked another one before.
 * - Static texts are marked with data-i18n="section.key" attributes;
 *   dynamic texts use QuestI18n.t("section.key").
 */
window.QuestI18n = (() => {
  const STORAGE_KEY = "qsr-lang";
  const DEFAULT_LANG = "en";

  let current = DEFAULT_LANG;
  let available = [];
  let strings = {};
  let fallbackStrings = {};
  let readyPromise = null;
  let hideSwitcher = false;

  const getPath = (obj, path) => {
    let cur = obj;
    for (const part of path.split(".")) {
      if (cur === undefined || cur === null) return undefined;
      cur = cur[part];
    }
    return cur;
  };

  const t = (key) => {
    const v = getPath(strings, key);
    if (v !== undefined) return v;
    const f = getPath(fallbackStrings, key);
    if (f !== undefined) return f;
    return key;
  };

  const fetchJSON = async (url) => {
    const res = await fetch(url, { cache: "no-cache" });
    if (!res.ok) throw new Error(`bad status code ${res.status} for ${url}`);
    return res.json();
  };

  const fetchStrings = async (code) => {
    const pack = await fetchJSON(`/lang/${code}.json`);
    return pack.strings || {};
  };

  const applyToPage = () => {
    document.querySelectorAll("[data-i18n]").forEach((el) => {
      el.textContent = t(el.getAttribute("data-i18n"));
    });
    document.querySelectorAll("[data-i18n-title]").forEach((el) => {
      document.title = t(el.getAttribute("data-i18n-title"));
    });
    document.documentElement.lang = current;
  };

  const findLang = (code) => available.find((l) => l.code === code);

  // Real flag image (embedded Twemoji SVG served by the server): emoji
  // flags are rendered as letter pairs by Chrome on Windows.
  const flagImg = (code) => {
    const img = document.createElement("img");
    img.src = `/flags/${code}.svg`;
    img.alt = "";
    img.width = 18;
    img.height = 18;
    img.style.cssText =
      "vertical-align:-3px;margin-right:6px;border-radius:2px;";
    return img;
  };

  const renderSwitcher = () => {
    let root = document.getElementById("qsr-lang-switcher");
    if (root === null) {
      root = document.createElement("div");
      root.id = "qsr-lang-switcher";
      root.style.cssText =
        "position:fixed;top:10px;right:10px;z-index:9999;font-family:Arial,sans-serif;";
      document.body.appendChild(root);
    }

    root.innerHTML = "";

    const toggle = document.createElement("button");
    toggle.type = "button";
    toggle.appendChild(flagImg(current));
    toggle.appendChild(
      document.createTextNode(`${current.toUpperCase()} ▾`),
    );
    toggle.title = t("common.chooseLanguage");
    toggle.style.cssText =
      "appearance:none;background:rgba(20,20,20,.75);color:#fff;border:1px solid rgba(255,255,255,.45);" +
      "border-radius:6px;padding:7px 11px;font-size:14px;cursor:pointer;";

    const menu = document.createElement("div");
    menu.style.cssText =
      "display:none;position:absolute;top:calc(100% + 4px);right:0;min-width:170px;" +
      "background:rgba(20,20,20,.95);border:1px solid rgba(255,255,255,.35);border-radius:6px;overflow:hidden;";

    for (const lang of available) {
      const item = document.createElement("button");
      item.type = "button";
      item.appendChild(flagImg(lang.code));
      item.appendChild(
        document.createTextNode(`${lang.name} (${lang.code.toUpperCase()})`),
      );
      item.style.cssText =
        "display:block;width:100%;text-align:left;appearance:none;background:transparent;color:#fff;" +
        "border:none;padding:9px 12px;font-size:14px;cursor:pointer;" +
        (lang.code === current ? "font-weight:bold;background:rgba(255,255,255,.14);" : "");
      item.addEventListener("click", () => {
        menu.style.display = "none";
        setLanguage(lang.code);
      });
      menu.appendChild(item);
    }

    toggle.addEventListener("click", (evt) => {
      evt.stopPropagation();
      menu.style.display = menu.style.display === "block" ? "none" : "block";
    });
    document.addEventListener("click", () => {
      menu.style.display = "none";
    });

    root.appendChild(toggle);
    root.appendChild(menu);
  };

  const setLanguage = async (code) => {
    if (findLang(code) === undefined) {
      code = DEFAULT_LANG;
    }
    try {
      strings = await fetchStrings(code);
    } catch {
      strings = {};
    }
    current = code;
    try {
      localStorage.setItem(STORAGE_KEY, code);
    } catch {}
    applyToPage();
    if (!hideSwitcher) {
      renderSwitcher();
    }
  };

  const init = (opts) => {
    if (opts !== undefined && opts.hideSwitcher === true) {
      hideSwitcher = true;
    }
    if (readyPromise !== null) return readyPromise;

    readyPromise = (async () => {
      let def = DEFAULT_LANG;
      try {
        const list = await fetchJSON("/lang/list.json");
        available = list.languages || [];
        def = list.default || DEFAULT_LANG;
      } catch {
        available = [{ code: DEFAULT_LANG, name: "English", flag: "🇬🇧" }];
      }
      if (available.length === 0) {
        available = [{ code: DEFAULT_LANG, name: "English", flag: "🇬🇧" }];
      }

      let preferred = null;
      try {
        preferred = localStorage.getItem(STORAGE_KEY);
      } catch {}
      if (preferred === null || findLang(preferred) === undefined) {
        preferred = findLang(def) !== undefined ? def : DEFAULT_LANG;
        if (findLang(preferred) === undefined) {
          preferred = available[0].code;
        }
      }
      current = preferred;

      // English strings are kept as a fallback for keys missing in the
      // chosen pack (the server already merges, this is belt-and-braces
      // for packs served without merging).
      if (current !== DEFAULT_LANG) {
        try {
          fallbackStrings = await fetchStrings(DEFAULT_LANG);
        } catch {
          fallbackStrings = {};
        }
      }

      try {
        strings = await fetchStrings(current);
      } catch {
        strings = {};
      }

      applyToPage();
      if (!hideSwitcher) {
        renderSwitcher();
      }
    })();

    return readyPromise;
  };

  return {
    init,
    t,
    applyToPage,
    setLanguage,
    get lang() {
      return current;
    },
    get languages() {
      return available;
    },
  };
})();
