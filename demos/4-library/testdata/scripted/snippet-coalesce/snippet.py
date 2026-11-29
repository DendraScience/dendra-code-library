def level(primary, backup):
    # the logger was reprogrammed and the field was renamed
    return primary if primary is not None else backup
