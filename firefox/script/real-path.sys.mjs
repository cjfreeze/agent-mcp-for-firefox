import { AppConstants } from "resource://gre/modules/AppConstants.sys.mjs";
import { FileUtils } from "resource://gre/modules/FileUtils.sys.mjs";

const SHARE_ALL = 7;
const OPEN_EXISTING = 3;
const BACKUP_SEMANTICS = 0x02000000; // needed to open folders
const LONGEST_WINDOWS_PATH = 32_768;

const ATTRIBUTE_GROUPS = 5;
const FULL_PATH = 0x08000000;
const LONGEST_MAC_PATH = 1024;

/**
 * Follows links to the one path that a file really has, where nsIFile.normalize()
 * can't: on Windows it doesn't follow them, and on macOS it misses that some
 * folders have a second path, such as /System/Volumes/Data/Users for /Users.
 * Throws if there is no such file.
 *
 * On Windows, paths like \\server\share are refused before they are opened,
 * because that would sign the user in to another computer. The caller can allow
 * them for a folder that Firefox uses anyway.
 */
export function realPath(path, mayBeRemote = false) {
  switch (AppConstants.platform) {
    case "win":
      if (!mayBeRemote && !/^[a-z]:[\\/]/i.test(path)) {
        throw new Error("Not a complete path with a drive letter.");
      }
      return windowsPath(path);
    case "macosx":
      return macPath(new FileUtils.File(path).path); // This refuses incomplete paths.
    default:
      return path;
  }
}

function windowsPath(path) {
  const ctypes = loadCtypes();
  const kernel32 = ctypes.open("kernel32.dll");
  try {
    const declare = (name, ...types) => kernel32.declare(name, ctypes.winapi_abi, ...types);
    const open = declare(
      "CreateFileW",
      ctypes.voidptr_t,
      ctypes.char16_t.ptr,
      ctypes.uint32_t,
      ctypes.uint32_t,
      ctypes.voidptr_t,
      ctypes.uint32_t,
      ctypes.uint32_t,
      ctypes.voidptr_t,
    );
    const getPath = declare(
      "GetFinalPathNameByHandleW",
      ctypes.uint32_t,
      ctypes.voidptr_t,
      ctypes.char16_t.ptr,
      ctypes.uint32_t,
      ctypes.uint32_t,
    );
    const close = declare("CloseHandle", ctypes.int32_t, ctypes.voidptr_t);

    const handle = open(path, 0, SHARE_ALL, null, OPEN_EXISTING, BACKUP_SEMANTICS, null);
    const found = ctypes.char16_t.array(LONGEST_WINDOWS_PATH)();
    const length = getPath(handle, found, LONGEST_WINDOWS_PATH, 0);
    close(handle);
    if (length === 0 || length >= LONGEST_WINDOWS_PATH) {
      throw new Error("There is no such file.");
    }
    return found.readString().replace(/^\\\\\?\\(UNC(?=\\))?/, (_, isNetwork) => (isNetwork ? "\\" : ""));
  } finally {
    kernel32.close();
  }
}

function macPath(path) {
  const ctypes = loadCtypes();
  const system = ctypes.open("/usr/lib/libSystem.B.dylib");
  try {
    const getAttributes = system.declare(
      "getattrlist",
      ctypes.default_abi,
      ctypes.int,
      ctypes.char.ptr,
      ctypes.voidptr_t,
      ctypes.voidptr_t,
      ctypes.size_t,
      ctypes.unsigned_int,
    );
    const Answer = ctypes.StructType("Answer", [
      { size: ctypes.uint32_t },
      { pathOffset: ctypes.int32_t }, // counted from here
      { pathSize: ctypes.uint32_t },
      { path: ctypes.char.array(LONGEST_MAC_PATH) },
    ]);
    const wanted = ctypes.uint32_t.array(1 + ATTRIBUTE_GROUPS)([ATTRIBUTE_GROUPS, FULL_PATH, 0, 0, 0, 0]);
    const answer = Answer();
    const failed = getAttributes(path, wanted.address(), answer.address(), Answer.size, 0);
    if (failed || answer.pathOffset !== 8) {
      throw new Error("There is no such file.");
    }
    return answer.path.readString();
  } finally {
    system.close();
  }
}

/** Firefox's own module for this has a different address in each version. */
function loadCtypes() {
  const scope = {};
  Cc["@mozilla.org/jsctypes;1"].createInstance()(scope);
  return scope.ctypes;
}
