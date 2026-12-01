/**
 * Parses Clash Verge / Clash Verge Rev / CFW `profiles.yaml` index entries
 * to extract user-friendly profile display names while skipping merge/script items
 * and omitting sensitive subscription URLs.
 */
function unquoteYamlScalar(raw) {
  const s = String(raw || '').trim();
  if (s.length >= 2 && ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'")))) {
    return s.slice(1, -1);
  }
  return s;
}

function parseClashVergeProfilesIndex(yamlText) {
  const lines = String(yamlText || '').replace(/\r\n/g, '\n').split('\n');
  const results = [];
  let inItems = false;
  let itemsKeyIndent = -1;
  let currentItem = null;
  let itemPropIndent = -1;

  const flushCurrent = () => {
    if (!currentItem) return;
    const type = String(currentItem.type || '').toLowerCase();
    if (type === 'remote' || type === 'local') {
      const uid = String(currentItem.uid || '').trim();
      const file = String(currentItem.file || (uid ? `${uid}.yaml` : '')).trim();
      if (file) {
        const updatedNum = Number(currentItem.updated);
        results.push({
          uid,
          type,
          name: String(currentItem.name || file).trim(),
          file,
          updatedMs: Number.isFinite(updatedNum) && updatedNum > 0
            ? (updatedNum < 1e12 ? updatedNum * 1000 : updatedNum)
            : 0,
        });
      }
    }
    currentItem = null;
    itemPropIndent = -1;
  };

  for (const rawLine of lines) {
    if (!rawLine.trim() || rawLine.trim().startsWith('#')) {
      continue;
    }
    const indentMatch = rawLine.match(/^(\s*)/);
    const indent = indentMatch ? indentMatch[1].length : 0;
    const trimmed = rawLine.trim();

    if (!inItems) {
      if (trimmed === 'items:' || trimmed.startsWith('items:')) {
        inItems = true;
        itemsKeyIndent = indent;
      }
      continue;
    }

    if (indent <= itemsKeyIndent && !trimmed.startsWith('-')) {
      flushCurrent();
      break;
    }

    if (trimmed.startsWith('- ')) {
      flushCurrent();
      currentItem = {};
      itemPropIndent = -1;
      const rest = trimmed.slice(2).trim();
      const colonIdx = rest.indexOf(':');
      if (colonIdx > 0) {
        const key = rest.slice(0, colonIdx).trim();
        const val = unquoteYamlScalar(rest.slice(colonIdx + 1));
        if (key === 'uid' || key === 'type' || key === 'name' || key === 'file' || key === 'updated') {
          currentItem[key] = val;
        }
        itemPropIndent = indent + 2;
      }
      continue;
    }

    if (!currentItem) continue;
    if (itemPropIndent === -1) {
      itemPropIndent = indent;
    }
    // Skip nested blocks such as extra/option headers inside an item.
    if (indent !== itemPropIndent) continue;

    const colonIdx = trimmed.indexOf(':');
    if (colonIdx > 0) {
      const key = trimmed.slice(0, colonIdx).trim();
      const val = unquoteYamlScalar(trimmed.slice(colonIdx + 1));
      if (key === 'uid' || key === 'type' || key === 'name' || key === 'file' || key === 'updated') {
        currentItem[key] = val;
      }
    }
  }

  flushCurrent();
  return results;
}

module.exports = {
  parseClashVergeProfilesIndex,
};
