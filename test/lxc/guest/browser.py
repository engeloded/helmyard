"""One run of Chromium on the laptop: browser.py PROFILE, with the steps as JSON on the input.

  ["open", URL]  ["click", NAME]  ["wait", TEXT, SECONDS]  ["gone", TEXT, SECONDS]  ["text"]  ["url"]  ["sleep", SECONDS]
  ["type", LABEL, TEXT]  ["click-start", START OF NAME]

It prints JSON: the answer of each step, or for the first that fails {"failed": why, "url": ..., "text": ...}. A
profile keeps its cookies from one run to the next.
"""
import json
import sys
import time

from selenium import webdriver
from selenium.common.exceptions import WebDriverException
from selenium.webdriver.chrome.service import Service
from selenium.webdriver.common.by import By


def quoted(text):
    return '"' + text + '"'


class Browser:
    def __init__(self, profile):
        options = webdriver.ChromeOptions()
        for flag in ("--headless=new", "--no-first-run", "--disable-gpu", "--disable-dev-shm-usage", "--no-sandbox", "--no-proxy-server",
                     "--window-size=1280,900", f"--user-data-dir={profile}"):
            options.add_argument(flag)
        self.driver = webdriver.Chrome(service=Service("/usr/bin/chromedriver"), options=options)
        self.driver.set_page_load_timeout(45)

    def text(self):
        return self.driver.execute_script("return document.body ? document.body.innerText : ''")

    def until(self, probe, seconds, why):
        end = time.monotonic() + seconds
        while True:
            try:
                if got := probe():
                    return got
            except WebDriverException:
                pass  # the page is changing
            if time.monotonic() > end:
                raise TimeoutError(why)
            time.sleep(0.3)

    def press(self, step, name):
        name = quoted(name)
        of = f"normalize-space()={name} or @aria-label={name}" if step == "click" else f"starts-with(normalize-space(), {name}) or starts-with(@aria-label, {name})"
        path = f"//*[self::button or self::a or @role='button' or @role='menuitem'][{of}]"
        one = next((e for e in self.driver.find_elements(By.XPATH, path) if e.is_displayed() and e.is_enabled()), None)
        return one is not None and (one.click() or True)

    def do(self, step, *args):
        if step == "open":
            self.driver.get(args[0])
            return True
        if step == "wait":
            return self.until(lambda: args[0] in self.text(), args[1] if len(args) > 1 else 20, f"no {args[0]!r}")
        if step == "gone":
            return self.until(lambda: self.text().strip() and args[0] not in self.text(), args[1] if len(args) > 1 else 20, f"{args[0]!r} stays")
        if step in ("click", "click-start"):
            return self.until(lambda: self.press(step, args[0]), 20, f"no button {args[0]!r}")
        if step == "click-through":  # a button of each page, until another one is there
            each, last = args
            return self.until(lambda: self.press("click", last) or (self.press("click", each) and False), 60, f"no button {last!r} after the pages of {each!r}")
        if step == "type":
            label = quoted(args[0])
            path = (f"//*[@aria-label={label}] | //*[@id=//label[normalize-space()={label}]/@for]"
                    f" | //label[normalize-space()={label}]//*[self::input or self::textarea]")
            self.until(lambda: self.driver.find_elements(By.XPATH, path), 20, f"no field {args[0]!r}")[0].send_keys(args[1])
            return True
        if step == "text":
            return self.text()
        if step == "url":
            return self.driver.current_url
        if step == "sleep":
            time.sleep(args[0])
            return True
        raise ValueError(step)


def main():
    browser, out = Browser(sys.argv[1]), []
    try:
        for step in json.load(sys.stdin):
            try:
                out.append(browser.do(*step))
            except (WebDriverException, TimeoutError) as error:
                why = f"{step[0]}: {str(error).splitlines()[0]}"
                try:
                    out.append({"failed": why, "url": browser.driver.current_url, "text": browser.text()})
                except WebDriverException:
                    out.append({"failed": why, "url": "", "text": ""})
                break
        time.sleep(0.5)
    finally:
        browser.driver.quit()  # writes the cookies
    json.dump(out, sys.stdout)


main()
