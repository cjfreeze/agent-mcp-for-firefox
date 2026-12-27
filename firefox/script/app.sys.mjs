export const NAME = "%NAME%";
export const DISPLAY_NAME = "%DISPLAY_NAME%";
export const VERSION = "%VERSION%";

export const content = (file) => `chrome://${NAME}/content/${file}`;

const inFolder = (file) => PathUtils.join(PathUtils.profileDir, NAME, file);
export const paths = {
  config: inFolder("config"),
  token: inFolder("token"),
  linkKey: inFolder("link-key"),
  log: inFolder("log"),
};
