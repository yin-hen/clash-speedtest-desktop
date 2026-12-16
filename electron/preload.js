const { contextBridge, ipcRenderer, webUtils } = require('electron');

contextBridge.exposeInMainWorld('desktopAPI', {
  getBackendInfo: () => ipcRenderer.invoke('app:getBackendInfo'),
  getAboutInfo: () => ipcRenderer.invoke('app:getAboutInfo'),
  checkUpdate: () => ipcRenderer.invoke('app:checkUpdate'),
  restartBackend: () => ipcRenderer.invoke('app:restartBackend'),
  loadSecurePrefs: () => ipcRenderer.invoke('securePrefs:load'),
  saveSecurePrefs: (payload) => ipcRenderer.invoke('securePrefs:save', payload),
  openConfigFile: () => ipcRenderer.invoke('dialog:openConfigFile'),
  listLocalProfiles: () => ipcRenderer.invoke('profiles:listLocal'),
  saveYamlFile: (yamlContent, defaultName) => ipcRenderer.invoke('dialog:saveYamlFile', yamlContent, defaultName),
  saveTextFile: (textContent, options) => ipcRenderer.invoke('dialog:saveTextFile', textContent, options),
  copyText: (text) => ipcRenderer.invoke('clipboard:writeText', text),
  openExternalUrl: (url) => ipcRenderer.invoke('shell:openExternal', url),
  getPathForFile: (file) => {
    if (webUtils && typeof webUtils.getPathForFile === 'function') {
      return webUtils.getPathForFile(file);
    }
    return file && file.path ? file.path : '';
  },
  onBackendExited: (handler) => {
    const wrapped = (_event, payload) => handler(payload);
    ipcRenderer.on('backend:exited', wrapped);
    return () => ipcRenderer.removeListener('backend:exited', wrapped);
  },
});
