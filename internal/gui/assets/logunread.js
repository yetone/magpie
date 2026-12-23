// logUnreadTip is what the title of a cap or a limit held as magpie's usage
// can't be read says of the file (UnreadFile): what is wrong with it, and
// that one in usage-archive/ can be moved out for the rest to be read.
// Imported by the pages that draw such a line.
const LOG_BROKEN = "it breaks off partway"; // usage.LogFault's Why
window.logUnreadTip = ({ file, why, archived }) => t("Couldn't read {file}: {why}", { file, why: why === LOG_BROKEN ? t("it breaks off partway") : why })
  + (archived ? "\n" + t("Move it out of usage-archive to lift this; the calls in it are then no longer counted") : "");
