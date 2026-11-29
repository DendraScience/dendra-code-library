def pressure_mb(v):
    """Barometric pressure in millibars (hPa). The GOES transmitter only
    carries a small number, so the logger compresses the reading; this
    undoes it."""
    return (v / 0.59) + 903
