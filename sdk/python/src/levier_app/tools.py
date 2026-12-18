"""App tool declarations.

``ToolSpec`` is defined next to the App adapter that dispatches it; this module
keeps the conventional ``levier_app.tools`` import path available without
duplicating the model.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from .app import Handler, ToolSpec

__all__ = ["Handler", "ToolSpec"]
