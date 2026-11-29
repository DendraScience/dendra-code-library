def pressure_mb(v):
    """Barometric pressure (millibars) from the GOES-transmitter encoding."""
    return (v / 0.59) + 903
