import { FileUtils } from "resource://gre/modules/FileUtils.sys.mjs";
import { config } from "./config.sys.mjs";
import { ToolError } from "./errors.sys.mjs";
import { siteOf } from "./permissions.sys.mjs";
import { realPath } from "./real-path.sys.mjs";
import { ANY_FOLDER, hostOf } from "./settings-file.sys.mjs";

/** Opens a file for a document, if it is in the folder that the settings name for it. */
export async function openUpload(call, frame, path) {
  // As with every setting, both the frame's site and the page's must allow it.
  const sites = [frame, frame.browsingContext.top.currentWindowGlobal].map((page) => hostOf(siteOf(page)));
  const file = resolve(path);
  const check = () => {
    for (const site of sites) {
      const folder = config.forHost(site).upload_folder;
      if (!folder) {
        return { refusal: "No folder is set for uploads. The setting is upload_folder. Only the user can change it." };
      }
      if (!file || isInProfile(file) || (folder !== ANY_FOLDER && !isInside(file, resolve(folder)))) {
        const place = folder === ANY_FOLDER ? "on this computer that may be uploaded" : `in ${folder}`;
        return { refusal: `There is no file "${path}" ${place}. The setting is upload_folder. Give a complete path.` };
      }
    }
    return {};
  };
  call.require(check);
  call.recheck();
  if (!file.isFile()) {
    throw new ToolError(`"${path}" is not a file.`);
  }
  return call.wait(File.createFromNsIFile(file));
}

/** The file that a path really leads to, without ".." and links, or null. */
function resolve(path) {
  try {
    const file = new FileUtils.File(realPath(path));
    file.normalize();
    return file.exists() ? file : null;
  } catch {
    return null;
  }
}

function isInside(file, folder) {
  let { parent } = file;
  while (folder && parent && !parent.equals(folder)) {
    parent = parent.parent;
  }
  return Boolean(folder && parent);
}

/** Passwords, cookies, cached pages and this program's own token are in there. */
const isInProfile = (file) =>
  ["ProfD", "ProfLD", "UAppData", "DefProfLRt"].some((key) =>
    isInside(file, resolve(Services.dirsvc.get(key, Ci.nsIFile).path)),
  );
