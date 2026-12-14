-- Drives the real Grid Editor Neovim plugin for the two-host direct-DTLS
-- acceptance proof. It records the actual buffer and remote-presence state so
-- the shell harness never mistakes a running sidecar for editor convergence.
-- Source: DI-pirov.
local document_id = assert(vim.env.GRID_DTLS_NVM_DOCUMENT_ID, "GRID_DTLS_NVM_DOCUMENT_ID is required")
local initial_text = assert(vim.env.GRID_DTLS_NVM_INITIAL_TEXT, "GRID_DTLS_NVM_INITIAL_TEXT is required")
local expected_text = assert(vim.env.GRID_DTLS_NVM_EXPECT_TEXT, "GRID_DTLS_NVM_EXPECT_TEXT is required")
local ready_path = assert(vim.env.GRID_DTLS_NVM_READY_PATH, "GRID_DTLS_NVM_READY_PATH is required")
local result_path = assert(vim.env.GRID_DTLS_NVM_RESULT_PATH, "GRID_DTLS_NVM_RESULT_PATH is required")

local editor = require("grid_editor")
local event_loop = vim.uv or vim.loop
local deadline = event_loop.now() + 30000

local function write_file(path, value)
  local handle, err = io.open(path, "w")
  if not handle then
    error("open " .. path .. ": " .. tostring(err))
  end
  handle:write(value)
  handle:close()
end

local function buffer_text()
  local buffer = editor.state.bufnr
  if not buffer or not vim.api.nvim_buf_is_valid(buffer) then
    return ""
  end
  return table.concat(vim.api.nvim_buf_get_lines(buffer, 0, -1, false), "\n")
end

local function peer_snapshot()
  local peers = {}
  for _, peer in ipairs(editor.state.peers or {}) do
    table.insert(peers, {
      participant_id = peer.participant_id,
      name = peer.name,
      color = peer.color,
      anchor = peer.anchor,
      head = peer.head,
    })
  end
  return peers
end

local function finish()
  local payload = {
    content = buffer_text(),
    session_ready = editor.state.session_ready,
    relay_connected = editor.state.relay_connected,
    peers = peer_snapshot(),
  }
  write_file(result_path, vim.json.encode(payload) .. "\n")
  vim.cmd("qa!")
end

local function wait_for_remote_edit()
  if buffer_text() == expected_text then
    finish()
    return
  end
  if event_loop.now() >= deadline then
    finish()
    return
  end
  vim.defer_fn(wait_for_remote_edit, 100)
end

local function wait_for_session()
  if editor.state.session_ready then
    -- Intent: Make the first edit only after the actual Neovim sidecar has
    -- caught up, so the direct-DTLS browser proof cannot replace remote text
    -- with a pre-open buffer. Source: DI-pirov.
    vim.api.nvim_buf_set_lines(editor.state.bufnr, 0, -1, false, vim.split(initial_text, "\n", { plain = true }))
    write_file(ready_path, "ready\n")
    wait_for_remote_edit()
    return
  end
  if event_loop.now() >= deadline then
    finish()
    return
  end
  vim.defer_fn(wait_for_session, 100)
end

editor.setup({
  relay_url = assert(vim.env.GRID_EDITOR_RELAY_URL, "GRID_EDITOR_RELAY_URL is required"),
  display_name = assert(vim.env.GRID_EDITOR_DISPLAY_NAME, "GRID_EDITOR_DISPLAY_NAME is required"),
  color = assert(vim.env.GRID_EDITOR_COLOR, "GRID_EDITOR_COLOR is required"),
})
editor.open(document_id)
wait_for_session()
